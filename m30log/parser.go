package m30log

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var severityNames = []string{
	"EMERG", "ALERT", "CRIT", "ERR", "WARN", "NOTICE", "INFO", "DEBUG",
}

var syslogDatePattern = regexp.MustCompile(`(^|[[:space:]>])([A-Z][a-z]{2} +[0-9]{1,2} +[0-9]{2}:[0-9]{2}:[0-9]{2})($|[[:space:]\[])`)

// Primary UDP syslog pattern: <5>kernel: [254407.080176] message
var udpLogPattern = regexp.MustCompile(`(?s)^<(\d{1,3})>([^:\[\s]+)(?:\[(\d+)\])?:\s?(.*)$`)

// Kernel monotonic uptime prefix: [254407.080176] remaining message
var kernelUptimePattern = regexp.MustCompile(`^\[(\d+\.\d+)\]\s?(.*)$`)

// Standard colon-separated MAC address
var macPattern = regexp.MustCompile(`(?i)\b([0-9a-f]{2}(?::[0-9a-f]{2}){5})\b`)

// Optional MediaTek fields: wcid=15 and DONE(rax0)
var wcidPattern = regexp.MustCompile(`\bwcid=(\d+)\b`)
var ifacePattern = regexp.MustCompile(`AP SETKEYS DONE\(([^)]+)\)`)

// Matches: <5>kernel: [254407.080176] message  OR  <11>rlalert: message
// // Uses (?s) so multi-line payloads or trailing spaces are preserved intact.
// var udpLogPattern = regexp.MustCompile(`(?s)^<(\d{1,3})>([^:\[\s]+)(?:\[(\d+)\])?:\s?(.*)$`)

func ParseLine(line string) (UDPLogEntry, error) {
	// Trim only trailing newline/null bytes sent by syslogd, preserving intentional spaces
	cleaned := strings.TrimRight(line, "\r\n\x00")
	return ParseUDPPacket(cleaned, "", time.Now())
}

// extractWiFiEvent inspects a kernel message for client MAC addresses and MediaTek state transitions.
func extractWiFiEvent(msg string) *WiFiEvent {
	macMatch := macPattern.FindStringSubmatch(msg)
	if macMatch == nil {
		return nil
	}

	event := &WiFiEvent{
		ClientMAC: strings.ToLower(macMatch[1]),
		EventType: "UNKNOWN",
		WCID:      -1,
	}

	// Classify the MediaTek 7981 driver stage
	switch {
	case strings.Contains(msg, "Rcv AUTH"):
		event.EventType = "AUTH"
	case strings.Contains(msg, "New Sta:"):
		event.EventType = "NEW_STA"
	case strings.Contains(msg, "Recv Assoc"):
		event.EventType = "ASSOC"
	case strings.Contains(msg, "AP SETKEYS DONE"):
		event.EventType = "SETKEYS_DONE"
	}

	if wcidMatch := wcidPattern.FindStringSubmatch(msg); wcidMatch != nil {
		event.WCID, _ = strconv.Atoi(wcidMatch[1])
	}

	if ifaceMatch := ifacePattern.FindStringSubmatch(msg); ifaceMatch != nil {
		event.Interface = ifaceMatch[1]
	}

	return event
}

// ParseUDPPacket parses a raw UDP syslog datagram and extracts kernel uptime and Wi-Fi telemetry.
func ParseUDPPacket(raw string, srcAddr string, receivedAt time.Time) (UDPLogEntry, error) {
	referenceTime := receivedAt
	if referenceTime.IsZero() {
		referenceTime = time.Now()
	}
	previousCreated := referenceTime.Unix()
	cleaned := strings.TrimRight(raw, "\r\n\x00")

	matches := udpLogPattern.FindStringSubmatch(cleaned)
	if matches == nil {
		// packet does not match M30 UDP format, Still save the log entry
		return UDPLogEntry{
			Created:      previousCreated,
			ReceivedAt:   receivedAt,
			SourceIP:     srcAddr,
			Priority:     0,
			Facility:     0,
			Severity:     "",
			Program:      "",
			PID:          0,
			KernelUptime: nil,
			WiFi:         nil,
			Message:      cleaned,
		}, nil
		//return db.UDPLogEntry{}, nil
		//		return db.UDPLogEntry{}, fmt.Errorf("packet does not match M30 UDP format: %q", cleaned)
	}

	pri, err := strconv.Atoi(matches[1])
	if err != nil {
		return UDPLogEntry{}, fmt.Errorf("invalid PRI value %q: %w", matches[1], err)
	}
	if pri > 191 {
		return UDPLogEntry{}, fmt.Errorf("PRI value %d is outside the syslog range 0-191", pri)
	}

	var pid int
	if matches[3] != "" {
		pid, err = strconv.Atoi(matches[3])
		if err != nil {
			return UDPLogEntry{}, fmt.Errorf("invalid PID value %q: %w", matches[3], err)
		}
	}

	msg := matches[4]
	var uptime *time.Duration
	var wifi *WiFiEvent

	// Extract kernel uptime and Wi-Fi client details if the source program is "kernel"
	if matches[2] == "kernel" {
		if upMatch := kernelUptimePattern.FindStringSubmatch(msg); upMatch != nil {
			if secs, err := strconv.ParseFloat(upMatch[1], 64); err == nil {
				d := time.Duration(secs * float64(time.Second))
				uptime = &d
				msg = upMatch[2] // Strip the uptime prefix from the clean message text
			}
		}
		wifi = extractWiFiEvent(msg)
	}

	created := determineUtcTime(cleaned, previousCreated)

	return UDPLogEntry{
		Created:      created,
		ReceivedAt:   receivedAt,
		SourceIP:     srcAddr,
		Priority:     pri,
		Facility:     pri / 8,
		Severity:     severityNames[pri%8],
		Program:      matches[2],
		PID:          pid,
		KernelUptime: uptime,
		WiFi:         wifi,
		Message:      msg,
	}, nil
}

// Date format from M30 email log is: Dec 27 09:40:08.
// The year is inferred from the reference timestamp, and the log timezone is
// assumed to be the server's local timezone.
func determineUtcTime(cleaned string, previousCreated int64) int64 {
	matches := syslogDatePattern.FindStringSubmatch(cleaned)
	if matches == nil {
		return previousCreated
	}

	t, err := time.ParseInLocation("Jan _2 15:04:05", matches[2], time.Local)
	if err != nil {
		return previousCreated
	}

	reference := time.Unix(previousCreated, 0).In(time.Local)
	t = t.AddDate(reference.Year(), 0, 0)

	nearest := t
	nearestDistance := t.Sub(reference)
	if nearestDistance < 0 {
		nearestDistance = -nearestDistance
	}
	for _, candidate := range []time.Time{t.AddDate(-1, 0, 0), t.AddDate(1, 0, 0)} {
		distance := candidate.Sub(reference)
		if distance < 0 {
			distance = -distance
		}
		if distance < nearestDistance {
			nearest = candidate
			nearestDistance = distance
		}
	}

	return nearest.UTC().Unix()
}
