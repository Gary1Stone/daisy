package m30log

import (
	"database/sql"
	"testing"
	"time"

	"github.com/gbsto/daisy/db"
)

func TestSaveM30LogLinesStoresParsedFields(t *testing.T) {
	testDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	testDB.SetMaxOpenConns(1)
	if _, err := testDB.Exec(m30LogTableSQL); err != nil {
		testDB.Close()
		t.Fatalf("create test table: %v", err)
	}

	previousDB := db.Conn
	db.Conn = testDB
	t.Cleanup(func() {
		db.Conn = previousDB
		if err := testDB.Close(); err != nil {
			t.Errorf("close test database: %v", err)
		}
	})

	receivedAt := time.Date(2026, time.December, 30, 20, 0, 0, 0, time.UTC)
	raw := "<30>kernel[123]: [254407.080176] AP SETKEYS DONE(rax0) wcid=15 client 5E:58:AF:CC:26:DA"
	if err := saveM30LogLines("email-1", receivedAt, raw); err != nil {
		t.Fatalf("saveM30LogLines() error = %v", err)
	}

	var sourceIP, severity, program, message string
	var priority, facility, pid, uptime, wifiWCID int
	var wifiMAC, wifiEvent, wifiInterface string
	err = testDB.QueryRow(`SELECT source_ip, priority, facility, severity, program, pid,
		KernelUptime, message, wifi_client_mac, wifi_event_type, wifi_interface, wifi_wcid
		FROM m30log WHERE email_message_id = ? AND line_number = 1`, "email-1").Scan(
		&sourceIP, &priority, &facility, &severity, &program, &pid, &uptime, &message,
		&wifiMAC, &wifiEvent, &wifiInterface, &wifiWCID,
	)
	if err != nil {
		t.Fatalf("read stored log fields: %v", err)
	}

	if sourceIP != "" || priority != 30 || facility != 3 || severity != "INFO" ||
		program != "kernel" || pid != 123 || uptime != 254407 ||
		message != "AP SETKEYS DONE(rax0) wcid=15 client 5E:58:AF:CC:26:DA" ||
		wifiMAC != "5E:58:AF:CC:26:DA" || wifiEvent != "SETKEYS_DONE" ||
		wifiInterface != "rax0" || wifiWCID != 15 {
		t.Errorf("unexpected persisted fields: sourceIP=%q priority=%d facility=%d severity=%q program=%q pid=%d uptime=%d message=%q wifiMAC=%q wifiEvent=%q wifiInterface=%q wifiWCID=%d",
			sourceIP, priority, facility, severity, program, pid, uptime, message,
			wifiMAC, wifiEvent, wifiInterface, wifiWCID)
	}
}
