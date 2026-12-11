package m30

import (
	"database/sql"
	"log"

	"github.com/gbsto/daisy/db"
)

type M30onlinePayload struct {
	Cmd     string      `json:"cmd"`     // HWM (High-water Mark) or SAVE
	ApiKey  string      `json:"apikey"`  // The API key
	Records []M30online `json:"records"` // The records
}

type M30online struct {
	Id       int    `json:"Id"`       // Record ID (Primary Key)
	Date     int    `json:"Date"`     // YYYYMMDD integer
	Mac      string `json:"Mac"`      // MAC address (uppercase)
	Hostname string `json:"Hostname"` // Device hostname
	Vendor   string `json:"Vendor"`   // Device Vendor
	IsRandom int    `json:"IsRandom"` // Is it a randomized MAC 1=yes
	IsWifi   int    `json:"IsWifi"`   // Is it on wifi 1=yes 0=ethernet
	Site     string `json:"Site"`     // What site this is for
	Source   string `json:"Source"`   // Hostname of the computer perfoming the scan
}

// Get the High-Water Marks
func (m *M30onlinePayload) GetHwm() (int, error) {
	cnt := 0
	query := "SELECT COALESCE(MAX(id), 0) FROM m30online" // If table is empty, would get a null error
	err := db.Conn.QueryRow(query).Scan(&cnt)
	if err != nil && err != sql.ErrNoRows {
		log.Println(err)
		return 0, err
	}
	return cnt, err
}

func (m *M30onlinePayload) SaveRecords() error {
	tx, err := db.Conn.Begin()
	if err != nil {
		log.Println(err)
		return err
	}
	defer tx.Rollback()

	//Prepare the insert statement
	const Query = "INSERT OR IGNORE INTO m30online (id, date, mac, hostname, vendor, is_random, is_wifi, site, source) VALUES (?,?,?,?,?,?,?,?,?)"
	stmt, err := tx.Prepare(Query)
	if err != nil {
		log.Printf("Error preparing M30 insert statement: %v", err)
		return err
	}
	defer stmt.Close()

	for _, r := range m.Records {
		_, err = stmt.Exec(r.Id, r.Date, r.Mac, r.Hostname, r.Vendor, r.IsRandom, r.IsWifi, r.Site, r.Source)
		if err != nil {
			log.Printf("Error saving M30 record for %v: %v", r.Id, err)
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		log.Println(err)
		return err
	}

	return nil
}

// func (m *M30online) GetRecords(hwm int) (records []M30online, err error) {
// 	query := "SELECT id, date, mac, hostname, vendor, is_random, is_wifi, site, source FROM m30online WHERE id>0"
// 	rows, err := db.Conn.Query(query, hwm)
// 	if err != nil {
// 		log.Println(err)
// 		return
// 	}
// 	defer rows.Close()

// 	for rows.Next() {
// 		var r M30online
// 		err = rows.Scan(&r.Id, r.Date, r.Mac, r.Hostname, r.Vendor, r.IsRandom, r.IsWifi, r.Site, r.Source)
// 		if err != nil {
// 			log.Println(err)
// 			return
// 		}
// 		records = append(records, r)
// 	}

// 	if err = rows.Err(); err != nil {
// 		log.Println(err)
// 		return
// 	}

// 	return
// }
