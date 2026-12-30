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

func TestParseUDPPacketExtractsCreatedTime(t *testing.T) {
	tests := []struct {
		name       string
		receivedAt time.Time
		raw        string
		want       time.Time
	}{
		{
			name:       "December log received in January",
			receivedAt: time.Date(2026, time.January, 2, 12, 0, 0, 0, time.Local),
			raw:        "<30>kernel: Dec 7 09:40:08 [254407.080176] message",
			want:       time.Date(2025, time.December, 7, 9, 40, 8, 0, time.Local),
		},
		{
			name:       "January log received in December",
			receivedAt: time.Date(2026, time.December, 30, 12, 0, 0, 0, time.Local),
			raw:        "<30>kernel: Jan 1 09:40:08 [254407.080176] message",
			want:       time.Date(2027, time.January, 1, 9, 40, 8, 0, time.Local),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			entry, err := ParseUDPPacket(test.raw, "", test.receivedAt)
			if err != nil {
				t.Fatalf("ParseUDPPacket() error = %v", err)
			}

			want := test.want.UTC().Unix()
			if entry.Created != want {
				t.Errorf("Created = %d, want %d", entry.Created, want)
			}
		})
	}
}

func TestDetermineUtcTimeUsesFallbackWithoutTimestamp(t *testing.T) {
	fallback := time.Date(2026, time.January, 2, 12, 0, 0, 0, time.UTC).Unix()
	if got := determineUtcTime("<30>kernel: message", fallback); got != fallback {
		t.Errorf("determineUtcTime() = %d, want fallback %d", got, fallback)
	}
}
