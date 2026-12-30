package m30log

import (
	"testing"
	"time"
)

func TestParseUDPPacketExtractsLogFields(t *testing.T) {
	receivedAt := time.Date(2026, time.December, 30, 20, 0, 0, 0, time.UTC)
	raw := "<30>kernel[123]: [254407.080176] AP SETKEYS DONE(rax0) wcid=15 client 5E:58:AF:CC:26:DA"

	entry, err := ParseUDPPacket(raw, "192.0.2.10", receivedAt)
	if err != nil {
		t.Fatalf("ParseUDPPacket() error = %v", err)
	}

	if entry.SourceIP != "192.0.2.10" ||
		entry.Priority != 30 ||
		entry.Facility != 3 ||
		entry.Severity != "INFO" ||
		entry.Program != "kernel" ||
		entry.PID != 123 {
		t.Fatalf("unexpected syslog fields: %+v", entry)
	}
	if entry.KernelUptime == nil || *entry.KernelUptime != 254407*time.Second+80176*time.Microsecond {
		t.Errorf("KernelUptime = %v, want 254407.080176s", entry.KernelUptime)
	}
	if entry.Message != "AP SETKEYS DONE(rax0) wcid=15 client 5E:58:AF:CC:26:DA" {
		t.Errorf("Message = %q", entry.Message)
	}
	if entry.WiFi == nil {
		t.Fatal("WiFi event is nil")
	}
	if entry.WiFi.ClientMAC != "5e:58:af:cc:26:da" ||
		entry.WiFi.EventType != "SETKEYS_DONE" ||
		entry.WiFi.Interface != "rax0" ||
		entry.WiFi.WCID != 15 {
		t.Errorf("unexpected WiFi fields: %+v", entry.WiFi)
	}
}

func TestParseUDPPacketRejectsOutOfRangePriority(t *testing.T) {
	if _, err := ParseUDPPacket("<192>kernel: message", "", time.Time{}); err == nil {
		t.Fatal("ParseUDPPacket() error = nil, want out-of-range PRI error")
	}
}
