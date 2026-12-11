package webserver

import (
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/gbsto/daisy/attacks"
	"github.com/gbsto/daisy/db"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/gofiber/template/html/v2"
	"github.com/valyala/fasthttp"
	"golang.org/x/crypto/acme/autocert"
	"gopkg.in/natefinch/lumberjack.v2"
)

//const domainName = "daisy.hopto.org"

func StartServer(daisyLogger *lumberjack.Logger) {
	// Constants
	httpsPort := os.Getenv("PORT")

	// Working Directories
	workingDir, err := os.Getwd()
	if err != nil {
		workingDir = "."
	}
	certDir := filepath.Join(workingDir, "certs")           // ./certs
	publicDir := filepath.Join(workingDir, "web", "public") // ./web/public
	viewsDir := filepath.Join(workingDir, "web", "views")   // ./web/views

	// Ensure certsCacheDir directory exists
	if _, err := os.Stat(certDir); os.IsNotExist(err) {
		err = os.MkdirAll(certDir, 0700)
		if err != nil {
			log.Println("failed to create certs directory:", err)
			return
		}
	} else if err != nil {
		log.Printf("failed to inspect certificate cache %q: %v", certDir, err)
	}

	// Initialize GoFiber html template engine
	engine := html.New(viewsDir, ".html")

	// Create GoFiber app
	app := fiber.New(fiber.Config{
		Views:              engine,
		ServerHeader:       "Daisy",
		AppName:            "Daisy App v2026.12.25",
		EnableIPValidation: true,
	})
	server := app.Server()
	server.MaxRequestBodySize = 5 * 1024 * 1024 // Allow images up to 5MBytes to be uploaded, default is normally 4MB

	// Give external access to the public folder
	app.Static("/", publicDir)
	app.Use(recover.New())

	app.Use(addHitCounter())
	addProtection(app)
	app.Use(secureOnly(httpsPort))
	// Register all your specific application routes
	routes(app)

	// Logger captures all traffic and potential errors
	app.Use(logger.New(logger.Config{
		Output: daisyLogger,
	}))

	// ATTACKS: Adding the catch-all middleware AFTER routes.Routes()
	// meaning if user asks for a page that does not exist, kick them out.
	app.Use(func(c *fiber.Ctx) error {
		// Determine the originator's IP address, even through multiple proxies
		ip := c.IP()
		ips := c.IPs() // If multiple IPs, use the first one
		if len(ips) > 0 {
			ip = ips[0]
		}
		// Record the attack
		var attack attacks.AttackInfo
		attack.Ip = ip
		attack.Method = c.Method()
		attack.Path = c.Path()
		attack.Browser = c.Get("User-Agent")
		attack.RecordAttack()
		// Set the status code to 404 Not Found
		c.Status(fiber.StatusNotFound)
		return c.Render("404", fiber.Map{ // HTML template is named "404.html"
			"Path": c.Path(),
		})
	})

	// Start the three listeners
	// Start server on HTTPS port 80, 443, 8443
	// Remember to open ports 8443, 443 and 80 in the windows firewall
	// And open ports 587 and 465 for sending email as well
	// Set port forwarding up on your ISP modem/router/wifi
	cleanup, err := startListeners(app, certDir)
	if err != nil {
		log.Fatal(err)
	}

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(shutdown)
	<-shutdown
	cleanup()
	db.Conn.Close()
}

func startListeners(app *fiber.App, certDir string) (func(), error) {
	domainName := os.Getenv("HOST")
	if domainName == "" {
		return nil, fmt.Errorf("HOST environment variable is not set")
	}
	httpsPort := os.Getenv("PORT")
	if httpsPort == "" {
		httpsPort = ":8443"
	}
	httpsPortName := strings.TrimPrefix(httpsPort, ":")

	// Let's Encrypt certificate manager
	manager := &autocert.Manager{
		Prompt:     autocert.AcceptTOS,
		HostPolicy: autocert.HostWhitelist(domainName),
		Cache:      autocert.DirCache(certDir),
	}

	// --------------------------------
	// Port 80 - HTTP / ACME challenge
	// --------------------------------

	httpHandler := manager.HTTPHandler(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(
				w, r,
				"https://"+domainName+":"+httpsPortName+r.URL.RequestURI(),
				http.StatusMovedPermanently,
			)
		}),
	)

	httpListener, err := net.Listen("tcp", ":80")
	if err != nil {
		return nil, fmt.Errorf("HTTP listener on :80: %w", err)
	}

	httpServer := &http.Server{Handler: httpHandler}
	var tlsServers []*fasthttp.Server
	var tlsListeners []net.Listener
	cleanup := func() {
		_ = httpServer.Shutdown(context.Background())
		for i, listener := range tlsListeners {
			_ = listener.Close()
			if i < len(tlsServers) {
				_ = tlsServers[i].Shutdown()
			}
		}
	}

	go func() {
		log.Println("HTTP listening on :80")

		if err := httpServer.Serve(httpListener); err != nil && err != http.ErrServerClosed {
			log.Printf("HTTP listener error: %v", err)
		}
	}()

	log.Printf("Checking autocert certificate for %s", domainName)
	if _, err := manager.GetCertificate(&tls.ClientHelloInfo{ServerName: domainName}); err != nil {
		log.Printf("Autocert certificate check failed for %s: %v; TLS handshakes will retry", domainName, err)
	} else {
		log.Printf("Autocert certificate ready for %s", domainName)
	}

	// --------------------------------
	// TLS configuration
	// --------------------------------

	tlsConfig := &tls.Config{
		GetCertificate: manager.GetCertificate,
		MinVersion:     tls.VersionTLS12,
		NextProtos: []string{
			"http/1.1",
			"acme-tls/1",
		},
	}

	// Fiber handler shared by both TLS listeners
	handler := app.Handler()

	// --------------------------------
	// Start HTTPS listeners
	// --------------------------------

	startHTTPS := func(port string) error {

		listener, err := net.Listen("tcp", ":"+port)
		if err != nil {
			return fmt.Errorf("HTTPS listener on :%s: %w", port, err)
		}

		tlsListener := tls.NewListener(listener, tlsConfig)

		server := &fasthttp.Server{
			Handler: handler,
			Name:    "Daisy",
		}

		go func() {
			log.Printf("HTTPS listening on :%s", port)

			if err := server.Serve(tlsListener); err != nil {
				log.Printf("HTTPS :%s error: %v", port, err)
			}
		}()
		tlsServers = append(tlsServers, server)
		tlsListeners = append(tlsListeners, tlsListener)

		return nil
	}

	if err := startHTTPS("443"); err != nil {
		cleanup()
		return nil, err
	}

	if err := startHTTPS("8443"); err != nil {
		cleanup()
		return nil, err
	}

	return cleanup, nil
}
