package m30log

/* 
	read the emails from gmail and parse them into the m30log table
	Nice to have: accurate timestamps converting "Dec 27 09:40:08" to UTC 

*/
import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	imap "github.com/emersion/go-imap"
	imapclient "github.com/emersion/go-imap/client"
	"github.com/gbsto/daisy/db"
)

const (
	m30EmailSubject = "M30-SYSTEM Logs"
	m30ImapServer   = "imap.gmail.com:993"
	m30PollInterval = 5 * time.Minute

	m30IMAPTimeout  = 30 * time.Second
	m30MaxEmailSize = 10 << 20 // 10 MiB; protects the importer from unexpectedly large messages.
)

var (
	startM30ImporterOnce sync.Once

	// These expressions are deliberately conservative. They remove common HTML
	// elements and turn common block elements into line breaks. For complex HTML,
	// a proper HTML-to-text library would be preferable.
	htmlTagRE     = regexp.MustCompile(`(?s)<[^>]*>`)
	htmlScriptRE  = regexp.MustCompile(`(?is)<(script|style)\b[^>]*>.*?</(script|style)\s*>`)
	htmlBreakRE   = regexp.MustCompile(`(?i)</?(p|div|br|tr|li|h[1-6])\b[^>]*>`)
	htmlSpaceRE   = regexp.MustCompile(`[ \t]+`)
	htmlNewlineRE = regexp.MustCompile(`\n[ \t]*\n[ \t]*\n+`)
)

const m30LogTableSQL = `CREATE TABLE IF NOT EXISTS m30log (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	created INTEGER NOT NULL DEFAULT (strftime('%s', 'now')),
	source_ip TEXT NOT NULL DEFAULT '',
	priority INTEGER NOT NULL DEFAULT 0,
	facility INTEGER NOT NULL DEFAULT 0,
	severity TEXT NOT NULL DEFAULT '',
	program TEXT NOT NULL DEFAULT '',
	pid INTEGER NOT NULL DEFAULT 0,
	KernelUptime INTEGER NOT NULL DEFAULT 0,
	message TEXT NOT NULL DEFAULT '',
	wifi_client_mac TEXT NOT NULL DEFAULT '',
	wifi_event_type TEXT NOT NULL DEFAULT '',
	wifi_interface TEXT NOT NULL DEFAULT '',
	wifi_wcid INTEGER NOT NULL DEFAULT 0,
	site TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT '',
	raw_line TEXT NOT NULL,
	email_message_id TEXT NOT NULL,
	line_number INTEGER NOT NULL,
	received_at INTEGER NOT NULL
) STRICT`

// StartM30EmailImporter initializes the raw-log table and polls Gmail's Sent
// mailbox when the configured Gmail credentials are available. Calling this
// function more than once will not start multiple polling goroutines.
func StartM30EmailImporter() {
	startM30ImporterOnce.Do(func() {
		if err := ensureM30LogTable(); err != nil {
			log.Printf("M30 email importer: failed to create m30log table: %v", err)
			return
		}

		if strings.TrimSpace(os.Getenv("EMAIL")) == "" ||
			strings.TrimSpace(os.Getenv("EMAILPWD")) == "" {
			log.Println("M30 email importer is disabled: EMAIL or EMAILPWD is not set")
			return
		}

		go func() {
			importM30SentEmails()

			ticker := time.NewTicker(m30PollInterval)
			defer ticker.Stop()

			for range ticker.C {
				importM30SentEmails()
			}
		}()
	})
}

func ensureM30LogTable() error {
	if _, err := db.Conn.Exec(m30LogTableSQL); err != nil {
		return err
	}

	rows, err := db.Conn.Query("PRAGMA table_info(m30log)")
	if err != nil {
		return err
	}

	columns := make(map[string]bool)
	for rows.Next() {
		var cid, notNull, primaryKey int
		var name, columnType string
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &primaryKey); err != nil {
			rows.Close()
			return err
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}

	// These columns were added after the original raw-log table was introduced.
	legacyColumns := []struct {
		name       string
		definition string
	}{
		{name: "raw_line", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "email_message_id", definition: "TEXT NOT NULL DEFAULT ''"},
		{name: "line_number", definition: "INTEGER NOT NULL DEFAULT 0"},
		{name: "received_at", definition: "INTEGER NOT NULL DEFAULT 0"},
	}
	for _, column := range legacyColumns {
		if columns[column.name] {
			continue
		}
		if _, err := db.Conn.Exec("ALTER TABLE m30log ADD COLUMN " + column.name + " " + column.definition); err != nil {
			return fmt.Errorf("add m30log.%s: %w", column.name, err)
		}
	}

	// Older records have no email receipt time. The original database insertion
	// time is the best available fallback; it is not the actual email timestamp.
	if _, err := db.Conn.Exec(`UPDATE m30log
		SET email_message_id = 'legacy:' || id,
		    line_number = id
		WHERE email_message_id = ''`); err != nil {
		return err
	}
	if _, err := db.Conn.Exec(`UPDATE m30log
		SET received_at = created
		WHERE received_at = 0`); err != nil {
		return err
	}

	_, err = db.Conn.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS m30log_email_line_idx
		ON m30log (email_message_id, line_number)`)
	return err
}

func importM30SentEmails() {
	server := strings.TrimSpace(os.Getenv("M30_IMAP_SERVER"))
	if server == "" {
		server = m30ImapServer
	}

	client, err := imapclient.DialTLS(server, nil)
	if err != nil {
		log.Printf("M30 email importer: IMAP connection failed: %v", err)
		return
	}
	// go-imap v1 applies this timeout to IMAP commands after connection.
	client.Timeout = m30IMAPTimeout
	defer func() {
		if err := client.Logout(); err != nil {
			log.Printf("M30 email importer: IMAP logout failed: %v", err)
		}
	}()

	if err := client.Login(os.Getenv("EMAIL"), os.Getenv("EMAILPWD")); err != nil {
		log.Printf("M30 email importer: Gmail login failed: %v", err)
		return
	}

	sentMailbox, err := findMailbox(client, "\\Sent", os.Getenv("M30_IMAP_SENT_MAILBOX"))
	if err != nil {
		log.Printf("M30 email importer: cannot find Gmail Sent mailbox: %v", err)
		return
	}
	trashMailbox, err := findMailbox(client, "\\Trash", os.Getenv("M30_IMAP_TRASH_MAILBOX"))
	if err != nil {
		log.Printf("M30 email importer: cannot find Gmail Trash mailbox: %v", err)
		return
	}

	status, err := client.Select(sentMailbox, false)
	if err != nil {
		log.Printf("M30 email importer: cannot select Sent mailbox %q: %v", sentMailbox, err)
		return
	}

	criteria := imap.NewSearchCriteria()
	criteria.Header = textproto.MIMEHeader{"Subject": []string{m30EmailSubject}}
	uids, err := client.UidSearch(criteria)
	if err != nil {
		log.Printf("M30 email importer: Gmail search failed: %v", err)
		return
	}

	for _, uid := range uids {
		if err := importM30Email(client, uid, status.UidValidity, trashMailbox); err != nil {
			log.Printf("M30 email importer: UID %d was not moved to Trash: %v", uid, err)
		}
	}
}

func findMailbox(client *imapclient.Client, specialUse, configuredName string) (string, error) {
	if configuredName != "" {
		return configuredName, nil
	}

	mailboxes := make(chan *imap.MailboxInfo, 16)
	listErr := make(chan error, 1)
	go func() {
		listErr <- client.List("", "*", mailboxes)
	}()

	var name string
	for mailbox := range mailboxes {
		for _, attribute := range mailbox.Attributes {
			if strings.EqualFold(attribute, specialUse) {
				if name == "" {
					name = mailbox.Name
				}
				break
			}
		}
	}
	if err := <-listErr; err != nil {
		return "", err
	}
	if name == "" {
		return "", fmt.Errorf("mailbox with special-use attribute %s was not listed; set the corresponding M30_IMAP_*_MAILBOX environment variable", specialUse)
	}
	return name, nil
}

func importM30Email(client *imapclient.Client, uid, uidValidity uint32, trashMailbox string) error {
	uidSet := new(imap.SeqSet)
	uidSet.AddNum(uid)
	section := &imap.BodySectionName{Peek: true}
	messages := make(chan *imap.Message, 1)
	fetchErr := make(chan error, 1)

	go func() {
		fetchErr <- client.UidFetch(uidSet, []imap.FetchItem{
			imap.FetchEnvelope,
			imap.FetchInternalDate,
			section.FetchItem(),
		}, messages)
	}()

	var fetched *imap.Message
	for message := range messages {
		fetched = message
	}
	if err := <-fetchErr; err != nil {
		return fmt.Errorf("fetch message: %w", err)
	}
	if fetched == nil {
		return errors.New("message no longer exists in Sent")
	}

	raw := fetched.GetBody(section)
	if raw == nil {
		return errors.New("message has no readable body")
	}

	rawMessage, err := readLimited(raw, m30MaxEmailSize)
	if err != nil {
		return fmt.Errorf("read email body: %w", err)
	}

	subject, messageID, body, sender, err := parseM30Email(rawMessage)
	if err != nil {
		return err
	}
	if !strings.EqualFold(strings.TrimSpace(subject), m30EmailSubject) {
		return nil
	}

	// Optional sender validation. Set M30_EMAIL_FROM to the expected sender
	// address if the mailbox may contain unrelated messages with this subject.
	expectedSender := strings.TrimSpace(os.Getenv("M30_EMAIL_FROM"))
	if expectedSender != "" && !strings.EqualFold(sender, expectedSender) {
		return fmt.Errorf("sender %q does not match configured M30_EMAIL_FROM %q", sender, expectedSender)
	}

	if messageID == "" {
		messageID = fmt.Sprintf("gmail-sent:%d:%d", uidValidity, uid)
	}
	receivedAt := fetched.InternalDate
	if receivedAt.IsZero() {
		receivedAt = time.Now()
	}

	if err := saveM30LogLines(messageID, receivedAt, body); err != nil {
		return fmt.Errorf("save message lines: %w", err)
	}

	if err := client.UidMove(uidSet, trashMailbox); err != nil {
		return fmt.Errorf("move processed message to Trash: %w", err)
	}
	return nil
}

func parseM30Email(raw []byte) (subject, messageID, body, sender string, err error) {
	message, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return "", "", "", "", fmt.Errorf("parse email: %w", err)
	}

	subject, err = new(mime.WordDecoder).DecodeHeader(message.Header.Get("Subject"))
	if err != nil {
		return "", "", "", "", fmt.Errorf("decode email subject: %w", err)
	}
	messageID = strings.TrimSpace(message.Header.Get("Message-ID"))

	if from := message.Header.Get("From"); from != "" {
		address, parseErr := mail.ParseAddress(from)
		if parseErr != nil {
			return "", "", "", "", fmt.Errorf("parse email sender: %w", parseErr)
		}
		sender = strings.TrimSpace(address.Address)
	}

	content, err := readLimited(message.Body, m30MaxEmailSize)
	if err != nil {
		return "", "", "", "", fmt.Errorf("read email MIME body: %w", err)
	}

	plain, htmlBody, err := extractMIMEBodies(textproto.MIMEHeader(message.Header), content)
	if err != nil {
		return "", "", "", "", fmt.Errorf("decode email body: %w", err)
	}
	body = strings.TrimSpace(plain)
	if body == "" {
		body = htmlToText(htmlBody)
	}
	if strings.TrimSpace(body) == "" {
		return "", "", "", "", errors.New("email has no text body")
	}
	return subject, messageID, body, sender, nil
}

func extractMIMEBodies(headers textproto.MIMEHeader, content []byte) (plain, htmlBody string, err error) {
	contentType := headers.Get("Content-Type")
	if contentType == "" {
		contentType = "text/plain"
	}
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return "", "", err
	}

	if strings.HasPrefix(strings.ToLower(mediaType), "multipart/") {
		boundary := params["boundary"]
		if boundary == "" {
			return "", "", errors.New("multipart email has no boundary")
		}

		// NextRawPart is important: NextPart transparently decodes quoted-printable
		// data, which would otherwise cause our explicit decoder to decode it twice.
		reader := multipart.NewReader(bytes.NewReader(content), boundary)
		for {
			part, nextErr := reader.NextRawPart()
			if nextErr == io.EOF {
				break
			}
			if nextErr != nil {
				return "", "", nextErr
			}

			disposition, _, _ := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
			if strings.EqualFold(disposition, "attachment") {
				_ = part.Close()
				continue
			}

			partContent, readErr := readLimited(part, m30MaxEmailSize)
			_ = part.Close()
			if readErr != nil {
				return "", "", readErr
			}

			partPlain, partHTML, extractErr := extractMIMEBodies(part.Header, partContent)
			if extractErr != nil {
				return "", "", extractErr
			}
			if plain == "" && strings.TrimSpace(partPlain) != "" {
				plain = partPlain
			}
			if htmlBody == "" && strings.TrimSpace(partHTML) != "" {
				htmlBody = partHTML
			}
		}
		return plain, htmlBody, nil
	}

	decoded, err := decodeTransferEncoding(content, headers.Get("Content-Transfer-Encoding"))
	if err != nil {
		return "", "", err
	}

	switch strings.ToLower(mediaType) {
	case "text/plain":
		return string(decoded), "", nil
	case "text/html":
		return "", string(decoded), nil
	default:
		return "", "", nil
	}
}

func decodeTransferEncoding(content []byte, encoding string) ([]byte, error) {
	var reader io.Reader = bytes.NewReader(content)
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "base64":
		reader = base64.NewDecoder(base64.StdEncoding, reader)
	case "quoted-printable":
		reader = quotedprintable.NewReader(reader)
	}
	return readLimited(reader, m30MaxEmailSize)
}

func htmlToText(input string) string {
	if strings.TrimSpace(input) == "" {
		return ""
	}
	input = htmlScriptRE.ReplaceAllString(input, " ")
	input = htmlBreakRE.ReplaceAllString(input, "\n")
	input = htmlTagRE.ReplaceAllString(input, " ")
	input = html.UnescapeString(input)
	input = strings.ReplaceAll(input, "\r\n", "\n")
	input = strings.ReplaceAll(input, "\r", "\n")

	lines := strings.Split(input, "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(htmlSpaceRE.ReplaceAllString(lines[i], " "))
	}
	input = strings.Join(lines, "\n")
	input = htmlNewlineRE.ReplaceAllString(input, "\n\n")
	return strings.TrimSpace(input)
}

func readLimited(reader io.Reader, limit int64) ([]byte, error) {
	content, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(content)) > limit {
		return nil, fmt.Errorf("content exceeds maximum permitted size of %d bytes", limit)
	}
	return content, nil
}

func saveM30LogLines(messageID string, receivedAt time.Time, body string) error {
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	tx, err := db.Conn.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	const query = `INSERT OR IGNORE INTO m30log
		(source_ip, priority, facility, severity, program, pid, KernelUptime, message,
		 wifi_client_mac, wifi_event_type, wifi_interface, wifi_wcid,
		 raw_line, email_message_id, line_number, received_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	stmt, err := tx.Prepare(query)
	if err != nil {
		return err
	}
	defer stmt.Close()

	attempted := 0
	for index, line := range lines {
		line = strings.TrimSuffix(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		entry, err := ParseUDPPacket(line, "", receivedAt)
		if err != nil {
			return fmt.Errorf("parse line %d: %w", index+1, err)
		}

		var uptime int64
		if entry.KernelUptime != nil {
			uptime = int64(entry.KernelUptime.Seconds())
		}
		var wifiClientMAC, wifiEventType, wifiInterface string
		var wifiWCID int
		if entry.WiFi != nil {
			wifiClientMAC = formatMac(entry.WiFi.ClientMAC)
			wifiEventType = entry.WiFi.EventType
			wifiInterface = entry.WiFi.Interface
			wifiWCID = entry.WiFi.WCID
		}

		result, err := stmt.Exec(
			entry.SourceIP, entry.Priority, entry.Facility, entry.Severity, entry.Program, entry.PID,
			uptime, entry.Message, wifiClientMAC, wifiEventType, wifiInterface, wifiWCID,
			line, messageID, index+1, receivedAt.Unix(),
		)
		if err != nil {
			return fmt.Errorf("insert line %d: %w", index+1, err)
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return fmt.Errorf("count inserted line %d: %w", index+1, err)
		}
		_ = affected // Zero means this line was already imported; that is not an error.
		attempted++
	}
	if attempted == 0 {
		return errors.New("email body contains no nonblank log lines")
	}
	return tx.Commit()
}

