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
	checkSpeedTest()

}

// 1. Check the speedtest table for no recent entries
func checkSpeedTest() (err error) {
	const msg = "The speed test probe was late sending data."
	uid := db.SYS_PROFILE.Uid
	gid := db.GetGid(db.SYS_PROFILE.Uid)

	type speedage struct {
		created int64
		age     int
		site    string
		source  string
		cid     int
		isnew   bool
	}
	var items []speedage

	// Check if the speed test is late (older than 24 hrs)
	query := `SELECT MAX(S.created) AS maxCreated, 
		CAST(strftime('%s', 'now') AS INTEGER) - MAX(S.created) AS seconds_old, 
		S.site, S.source, D.cid
		FROM speedtest S
		LEFT JOIN devices D ON D.name = S.Source
		GROUP BY S.source`
	rows, err := db.Conn.Query(query)
	if err != nil {
		log.Println(err)
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var item speedage
		err := rows.Scan(&item.created, &item.age, &item.site, &item.source, &item.cid)
		if err != nil {
			log.Println(err)
			return err
		} else {
			item.isnew = false
			items = append(items, item)
		}
	}
	if err = rows.Err(); err != nil {
		log.Println(err)
		return err
	}

	// Check if there is an existing ALERT message
	query = `SELECT COUNT(*) FROM action_log L
		LEFT JOIN alerts A ON A.aid=L.aid
		WHERE L.action='ALERT' AND L.originator=? AND L.cid=? AND A.gid=? AND A.ack IS NULL`
	for i := range items {
		cnt := 0
		err := db.Conn.QueryRow(query, uid, items[i].cid, gid).Scan(&cnt)
		if err != nil && err != sql.ErrNoRows {
			log.Println(err)
			return err
		}
		if cnt == 0 {
			items[i].isnew = true
		}
	}

	const day int = 86400 //86400 seconds is 24 hours
	for i := range items {
		if items[i].age > day && items[i].isnew {
			txt := fmt.Sprintf("%s:  %s. %s", items[i].site, items[i].source, msg)
			err = createAlert(txt, uid, gid, items[i].cid)
			if err != nil {
				log.Println(err)
				return
			}
		}
	}
	return
}

func createAlert(note string, uid, gid, cid int) error {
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
	newAlert.AddAlert()
	if newAlert.Id == 0 {
		return errors.New("adding alert failed")
	}
	return nil
}
