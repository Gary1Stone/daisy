package m30log

import (
	"log"
	"os"
	"strings"
	"time"

	"github.com/gbsto/daisy/db"
)

type M30status struct {
	Id         int    `json:"id"`         // Primary key
	Site       string `json:"site"`       // Site data
	Source     string `json:"source"`     // Hostname of this computer
	Created    int    `json:"created"`    // UTC created date
	Report     int    `json:"Report"`     // YYYYMMDDHH of the report (groups rows into a report)
	Title      string `json:"title"`      // Name of the issue found
	Severity   int    `json:"severity"`   // How severe is the issue (1 to 4)
	Occurances int    `json:"occurances"` // How many times the issue was in the log file
	Occurs     int    `json:"occurs"`     // The first ocurance of the issue in the log file
	Sample1    string `json:"sample1"`    // An example of the issue copied from the log file
	Sample2    string `json:"sample2"`    // A second example
	Sample3    string `json:"sample3"`    // A third example
}

// Save the M30 log summary
func SaveM30Report(r []M30status) error {

	site := os.Getenv("SITE_ID")
	source, err := os.Hostname()
	if err != nil {
		source = "unknown"
	}

	tx, err := db.Conn.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	//Prepare the insert statement
	query := "INSERT INTO m30status (site, source, report, title, severity, occurances, occurs, sample1, sample2, sample3) VALUES (?,?,?,?,?,?,?,?,?,?)"
	stmt, err := tx.Prepare(query)
	if err != nil {
		return err
	}
	defer stmt.Close()

	// Execute the insert statement
	for _, r := range r {
		_, err = stmt.Exec(site, source, r.Report, r.Title, r.Severity, r.Occurances, r.Occurs, r.Sample1, r.Sample2, r.Sample3)
		if err != nil {
			return err
		}
	}

	if err = tx.Commit(); err != nil {
		return err
	}
	return nil
}

func GetM30Records(hwm int) ([]M30status, error) {
	var items []M30status
	query := `SELECT id, site, source, created, report, title, severity, occurances, occurs, sample1, sample2, sample3 
		FROM m30status 
		WHERE id>? 
		ORDER BY id ASC`
	rows, err := db.Conn.Query(query, hwm)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var item M30status
		err := rows.Scan(&item.Id, &item.Site, &item.Source, &item.Created, &item.Report, &item.Title, &item.Severity,
			&item.Occurances, &item.Occurs, &item.Sample1, &item.Sample2, &item.Sample3)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

// WiFiEvent holds structured metadata extracted from MediaTek MT7981 driver messages.
type WiFiEvent struct {
	ClientMAC string // Normalized lowercase MAC (e.g., "5e:58:af:cc:26:da")
	EventType string // e.g., "AUTH", "NEW_STA", "ASSOC", "SETKEYS_DONE"
	Interface string // e.g., "rax0" (when reported)
	WCID      int    // Wireless Client ID (-1 if not present in line)
}

// UDPLogEntry represents a parsed syslog packet received over UDP from the D-Link M30.
type UDPLogEntry struct {
	Created      int64
	ReceivedAt   time.Time //
	SourceIP     string
	Priority     int
	Facility     int
	Severity     string
	Program      string
	PID          int
	KernelUptime *time.Duration // Non-nil when kernel boot offset [seconds.micros] is present
	WiFi         *WiFiEvent     // Non-nil when a Wi-Fi client MAC/event is detected
	Message      string
}

// Save the M30 log record
func (r *UDPLogEntry) SaveRecord() error {

	tx, err := db.Conn.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Prepare the insert statement
	const query = `INSERT INTO m30log 
	(source_ip, priority, facility, severity, program, pid, KernelUptime, Message, wifi_client_mac, wifi_event_type, wifi_interface, wifi_wcid, created) 
	VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`
	stmt, err := tx.Prepare(query)
	if err != nil {
		log.Println(err)
		return err
	}
	defer stmt.Close()

	var uptime int64
	if r.KernelUptime != nil {
		uptime = int64(r.KernelUptime.Seconds())
	}

	var wifiClientMAC, wifiEventType, wifiInterface string
	var wifiWCID int
	if r.WiFi != nil {
		wifiClientMAC = formatMac(r.WiFi.ClientMAC)
		wifiEventType = r.WiFi.EventType
		wifiInterface = r.WiFi.Interface
		wifiWCID = r.WiFi.WCID
	}

	// Execute the insert statement
	_, err = stmt.Exec(r.SourceIP, r.Priority, r.Facility, r.Severity, r.Program, r.PID, uptime, r.Message, wifiClientMAC, wifiEventType, wifiInterface, wifiWCID, r.Created)
	if err != nil {
		log.Println(err)
		return err
	}

	if err = tx.Commit(); err != nil {
		return err
	}
	return nil
}

func formatMac(mac string) string {
	return strings.ToUpper(strings.ReplaceAll(mac, "-", ":"))
}

// The second hexadecimal digit of a MAC address changes for randomization.
// If this digit is a 2, 6, A, or E, it indicates a randomized
// If the second hexadecimal digit is one of these values, we can assume it's a mobile device.
// func IsRandomMac(macAddress string) int {
// 	if len(macAddress) < 2 {
// 		return 0
// 	}
// 	switch macAddress[1] {
// 	case '2', '6', 'A', 'E', 'a', 'e':
// 		return 1
// 	}
// 	return 0
// }
