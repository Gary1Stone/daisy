package alerts

import (
	"database/sql"
	"errors"
	"fmt"
	"log"

	"github.com/gbsto/daisy/actions"
	"github.com/gbsto/daisy/db"
)

func CheckForLateProbes() {
	uid := db.SYS_PROFILE.Uid
	gid := db.GetGid(db.SYS_PROFILE.Uid)

	// Speedtest settings
	const speedMsg = "The speed test probe was late sending data."
	const speedSrc = "SPEED_PROBE"
	const speedGap = 86400 // 86400 seconds is 24 hours
	const speedQuery = `SELECT MAX(S.created) AS maxCreated, 
		CAST(strftime('%s', 'now') AS INTEGER) - MAX(S.created) AS seconds_old, 
		S.site, S.source, D.cid
		FROM speedtest S
		LEFT JOIN devices D ON D.name = S.Source
		GROUP BY S.source`
	err := manageAlerts(uid, gid, speedGap, speedMsg, speedSrc, speedQuery)
	if err != nil {
		log.Println(err)
	}

	// Speedtest settings
	const m30Msg = "The D'Link M30 probe was late sending data."
	const m30Src = "M30_PROBE"
	const m30Gap = 3600 // 3600  seconds is 1 hour
	const m30Query = `SELECT MAX(M.created) AS maxCreated,
 		CAST(strftime('%s', 'now') AS INTEGER) - MAX(M.created) AS seconds_old,
 		M.site, M.source, D.cid
 		FROM m30status M
 		LEFT JOIN devices D ON D.name = M.Source
 		GROUP BY M.source`
	err = manageAlerts(uid, gid, m30Gap, m30Msg, m30Src, m30Query)
	if err != nil {
		log.Println(err)
	}

	// DHCP (tap) settings
	const dhcpMsg = "The DHCP probe was late sending data."
	const dhcpSrc = "DHCP_PROBE"
	const dhcpGap = 3600 // 3600  seconds is 1 hour
	const dhcpQuery = `SELECT MAX(M.created) AS maxCreated,
		CAST(strftime('%s', 'now') AS INTEGER) - MAX(M.created) AS seconds_old,
		M.site, M.host, D.cid
		FROM dhcp M
		LEFT JOIN devices D ON D.name = M.host
		GROUP BY M.host`
	err = manageAlerts(uid, gid, dhcpGap, dhcpMsg, dhcpSrc, dhcpQuery)
	if err != nil {
		log.Println(err)
	}
}

func createAlert(note, src string, uid, gid, cid int) error {
	// step 1 - add an action
	var act actions.Action
	act.Active = 1
	act.Originator = uid // This is the system
	act.Uid = 0          // The alert is for any user in the group, not a specific user
	act.Gid = gid        // Group ID
	act.Action = "ALERT" // Flag it as an alert
	act.Cid = cid        // This is the computer with the problem
	act.Sid = 0          // Software is not the problem
	act.Impact = 0       // No other users need to be notified
	act.Notes = note     // The message
	err := act.AddAction(uid)
	if err != nil {
		log.Println(err)
	}

	// step 2 - add the alert for that action
	var newAlert Alert
	newAlert.Aid = act.Aid // The action ID returned in step 1
	newAlert.Uid = 0       // Not for a specific user
	newAlert.Gid = gid     // For everyone in the group
	newAlert.Ack = 0       // Not accknowledged yet
	newAlert.Wait = 0      // Don't have to wait to notify users
	newAlert.Src = src
	newAlert.AddAlert()
	if newAlert.Id == 0 {
		return errors.New("adding alert failed")
	}
	return nil
}

func ackProbeAlert(uid, aid int) error {
	var a Alert
	a.AckAlert(uid, uid, aid, true, true, true)
	actions.AckAction(uid, aid, true, true, true)
	return nil
}

// 1. Check the speedtest table for no recent entries
func manageAlerts(uid, gid, gap int, msg, src, query string) error {
	type ageDetails struct {
		created int64
		age     int
		site    string
		source  string
		cid     int
		aid     int
	}
	var items []ageDetails

	// Check if the speed test is late (older than 24 hrs)
	rows, err := db.Conn.Query(query)
	if err != nil {
		log.Println(err)
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var item ageDetails
		err := rows.Scan(&item.created, &item.age, &item.site, &item.source, &item.cid)
		if err != nil {
			log.Println(err)
			return err
		} else {
			items = append(items, item)
		}
	}
	if err = rows.Err(); err != nil {
		log.Println(err)
		return err
	}

	// Check if there is an existing open ALERT message for this src
	query = `SELECT COALESCE(L.aid, 0) FROM action_log L
		LEFT JOIN alerts A ON A.aid=L.aid
		WHERE L.action='ALERT' AND L.originator=? AND L.cid=? AND A.gid=? AND A.ack IS NULL AND A.src=?`
	for i := range items {
		aid := 0
		err := db.Conn.QueryRow(query, uid, items[i].cid, gid, src).Scan(&aid)
		if err != nil && err != sql.ErrNoRows {
			log.Println(err)
			return err
		}
		items[i].aid = aid
	}

	for i := range items {
		if items[i].age > gap && items[i].aid == 0 { // More than a day old and no existing alerts, then add the alert
			txt := fmt.Sprintf("%s:  %s. %s", items[i].site, items[i].source, msg)
			err := createAlert(txt, src, uid, gid, items[i].cid)
			if err != nil {
				log.Println(err)
			}
		} else if items[i].age < gap && items[i].aid > 0 {
			err = ackProbeAlert(uid, items[i].aid)
			if err != nil {
				log.Println(err)
			}
		}
	}
	return nil
}

// func checkM30Log(uid, gid int) {
// 	const msg = "The D'Link M30 probe was late sending data."
// 	const src = "M30_PROBE"

// 	type m30age struct {
// 		created int64
// 		age     int
// 		site    string
// 		source  string
// 		cid     int
// 		aid     int
// 	}
// 	var items []m30age

// 	// Check if the speed test is late (older than 24 hrs)
// 	query := `SELECT MAX(M.created) AS maxCreated,
// 		CAST(strftime('%s', 'now') AS INTEGER) - MAX(M.created) AS seconds_old,
// 		M.site, M.source, D.cid
// 		FROM m30status M
// 		LEFT JOIN devices D ON D.name = M.Source
// 		GROUP BY M.source`
// 	rows, err := db.Conn.Query(query)
// 	if err != nil {
// 		log.Println(err)
// 		return
// 	}
// 	defer rows.Close()
// 	for rows.Next() {
// 		var item m30age
// 		err := rows.Scan(&item.created, &item.age, &item.site, &item.source, &item.cid)
// 		if err != nil {
// 			log.Println(err)
// 			return
// 		} else {
// 			items = append(items, item)
// 		}
// 	}
// 	if err = rows.Err(); err != nil {
// 		log.Println(err)
// 		return
// 	}

// 	// Check if there is an existing ALERT message for M30
// 	query = `SELECT COUNT(*), COALESCE(L.aid, 0) FROM action_log L
// 		LEFT JOIN alerts A ON A.aid=L.aid
// 		WHERE L.action='ALERT' AND L.originator=? AND L.cid=? AND A.gid=? AND A.ack IS NULL AND src=?`
// 	for i := range items {
// 		cnt := 0
// 		aid := 0
// 		err := db.Conn.QueryRow(query, uid, items[i].cid, gid, src).Scan(&cnt, &aid)
// 		if err != nil && err != sql.ErrNoRows {
// 			log.Println(err)
// 			return
// 		}
// 		if cnt == 0 {
// 			items[i].aid = aid
// 		}
// 	}

// 	const hour int = 3600 // 3600 seconds is 1 hours
// 	for i := range items {
// 		if items[i].age > hour && items[i].aid == 0 {
// 			txt := fmt.Sprintf("%s:  %s. %s", items[i].site, items[i].source, msg)
// 			err = createAlert(txt, src, uid, gid, items[i].cid)
// 			if err != nil {
// 				log.Println(err)
// 				return
// 			}
// 		} else if items[i].age < hour && items[i].aid > 0 {
// 			err = AckProbeAlert(uid, gid, items[i].aid)
// 			if err != nil {
// 				log.Println(err)
// 			}
// 		}
// 	}
// }

// func CheckForLateProbes() {

// 	uid := db.SYS_PROFILE.Uid
// 	gid := db.GetGid(db.SYS_PROFILE.Uid)
// 	checkSpeedTest(uid, gid) // New results come in once a day (2 am)
// 	checkM30Log(uid, gid)    // New results come in once an hour
// }

// // 1. Check the speedtest table for no recent entries
// func checkSpeedTest(uid, gid int) {
// 	const msg = "The speed test probe was late sending data."
// 	const src = "SPEED_PROBE"

// 	type speedage struct {
// 		created int64
// 		age     int
// 		site    string
// 		source  string
// 		cid     int
// 		aid     int
// 	}
// 	var items []speedage

// 	// Check if the speed test is late (older than 24 hrs)
// 	query := `SELECT MAX(S.created) AS maxCreated,
// 		CAST(strftime('%s', 'now') AS INTEGER) - MAX(S.created) AS seconds_old,
// 		S.site, S.source, D.cid
// 		FROM speedtest S
// 		LEFT JOIN devices D ON D.name = S.Source
// 		GROUP BY S.source`
// 	rows, err := db.Conn.Query(query)
// 	if err != nil {
// 		log.Println(err)
// 		return
// 	}
// 	defer rows.Close()
// 	for rows.Next() {
// 		var item speedage
// 		err := rows.Scan(&item.created, &item.age, &item.site, &item.source, &item.cid)
// 		if err != nil {
// 			log.Println(err)
// 			return
// 		} else {
// 			items = append(items, item)
// 		}
// 	}
// 	if err = rows.Err(); err != nil {
// 		log.Println(err)
// 		return
// 	}

// 	// Check if there is an existing open ALERT message for speedtest
// 	query = `SELECT COUNT(*), COALESCE(L.aid, 0) FROM action_log L
// 		LEFT JOIN alerts A ON A.aid=L.aid
// 		WHERE L.action='ALERT' AND L.originator=? AND L.cid=? AND A.gid=? AND A.ack IS NULL AND A.src=?`
// 	for i := range items {
// 		cnt := 0
// 		aid := 0
// 		err := db.Conn.QueryRow(query, uid, items[i].cid, gid, src).Scan(&cnt, &aid)
// 		if err != nil && err != sql.ErrNoRows {
// 			log.Println(err)
// 			return
// 		}
// 		if cnt == 0 {
// 			items[i].aid = aid
// 		}
// 	}

// 	const day int = 86400 // 86400 seconds is 24 hours
// 	for i := range items {
// 		if items[i].age > day && items[i].aid == 0 { // More than a day old and no existing alerts, then add the alert
// 			txt := fmt.Sprintf("%s:  %s. %s", items[i].site, items[i].source, msg)
// 			err := createAlert(txt, src, uid, gid, items[i].cid)
// 			if err != nil {
// 				log.Println(err)
// 			}
// 		} else if items[i].age < day && items[i].aid > 0 {
// 			err = AckProbeAlert(uid, gid, items[i].aid)
// 			if err != nil {
// 				log.Println(err)
// 			}
// 		}
// 	}
// }
