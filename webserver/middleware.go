package webserver

import (
	"fmt"
	"log"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gbsto/daisy/db"
	"github.com/gbsto/daisy/logins"
	"github.com/gbsto/daisy/passkey"
	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/limiter"
	"github.com/gofiber/helmet/v2"
)

func addProtection(app *fiber.App) {
	app.Use(helmet.New()) // Set some security headers on all responses

	// Prevent frequent pings (DoS attacks)
	app.Use(limiter.New(limiter.Config{
		Max:               120,
		Expiration:        10 * time.Second,
		LimiterMiddleware: limiter.SlidingWindow{},
	}))

	// Prevent cross-site reference        PREVENTS AJAX CALLS FROM WORKING BECAUSE NO COOKIE IS RETURNED
	// app.Use(csrf.New(csrf.Config{
	// 	KeyLookup:      "header:X-Csrf-Token", // You can also use "form:csrf" for form submissions
	// 	CookieName:     "csrf_token",
	// 	Expiration:     36000,
	// 	CookieSecure:   true, // Set it to true if using HTTPS
	// 	CookieSameSite: "Lax",
	// 	CookieHTTPOnly: true,
	// 	CookieDomain:   "daisy.hopto.org",
	// }))

	// Confirm its not a banned IP address
	app.Use(func(c *fiber.Ctx) error {
		ip := c.IP()
		ips := c.IPs()
		if len(ips) > 0 {
			ip = ips[0]
		}

		if logins.IsBanned(ip) {
			log.Printf("The user at %v is banned\n", ip)
			return c.Status(fiber.StatusForbidden).Redirect("banned.html")
		}
		return c.Next()
	})
}

// Check the JSON Web Token (JWT) to ensure it is valid
func checkToken(c *fiber.Ctx) error {
	// Get the cookie off the request
	cookieName := os.Getenv("JWT")
	tokenString := c.Cookies(cookieName)
	if len(tokenString) == 0 {
		log.Println("tokenString has zero length")
		return c.Status(fiber.StatusOK).Redirect("index.html")
	}

	jwtInfo, expired, err := passkey.DecodeJwtToken(tokenString)
	if err != nil || expired {
		log.Println("jwtInfo has expired or an error", err)
		c.ClearCookie(cookieName)
		return c.Status(fiber.StatusOK).Redirect("index.html")
	}

	if expired || jwtInfo.Uid < 1 || len(jwtInfo.Session) < 6 || len(jwtInfo.Ip) < 6 {
		log.Println("jwtInfo has expired or userid=0 or session id to small, or ip to small")
		c.ClearCookie(cookieName)
		return c.Status(fiber.StatusOK).Redirect("index.html")
	}

	oldSession, oldIP, err := logins.GetLastSessionByUid(jwtInfo.Uid)
	if err != nil {
		log.Println(err)
	}

	if oldSession != jwtInfo.Session || oldIP != jwtInfo.Ip {
		log.Println("Session terminated")
		c.ClearCookie(cookieName)
		return c.Status(fiber.StatusOK).Redirect("index.html")
	}

	// Attach to the request
	c.Locals("curUid", fmt.Sprintf("%v", jwtInfo.Uid))
	c.Locals("user", fmt.Sprintf("%v", jwtInfo.User))
	c.Locals("fullname", fmt.Sprintf("%v", jwtInfo.Fullname))
	c.Locals("permissions", fmt.Sprintf("%v", jwtInfo.Permissions))
	c.Locals("timezone", fmt.Sprintf("%v", jwtInfo.Timezone))
	c.Locals("tzoff", fmt.Sprintf("%v", jwtInfo.Tzoff))
	return c.Next()
}

// Count the number of requests (hits) the web server recieves within 15-minute intervals
// Global atomic counter for requests in the current 15-minute interval
var hitCounter uint64 = 0

// Atomically get the current count and reset it to 0 for the next interval
func ResetHits() {
	count := atomic.SwapUint64(&hitCounter, 0)
	db.LogHits(count)
}

// Ask GoFiber to use this hit counter
// Counts requests: activate after recovery but before protection logic!
// app.Use(middleware.AddHitCounter())
// This Increments the hit counter for each incoming request.
func addHitCounter() fiber.Handler {
	return func(c *fiber.Ctx) error {
		atomic.AddUint64(&hitCounter, 1)
		return c.Next()
	}
}

// This function redirects all http traffic to https
// Check if the request is over HTTPS
// Redirect HTTP requests to HTTPS
func secureOnly(port string) fiber.Handler {
	return func(c *fiber.Ctx) error {
		if c.Protocol() == "https" {
			return c.Next()
		}
		targetHost := c.Hostname()
		port = strings.TrimSpace(port)
		if port != "" && port != ":80" && port != ":443" {
			targetHost += port
		}
		targetURL := "https://" + targetHost + c.OriginalURL()
		return c.Redirect(targetURL, fiber.StatusMovedPermanently)
	}
}
