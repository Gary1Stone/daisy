package tap

import (
	"encoding/json"
	"log"

	"github.com/gbsto/daisy/db"
)

type netcounts struct {
	site    string
	network string
	day     int64 // UNIX UTC timestamp
	count   int
}

/*
-- List entries occurring within 5 minutes of the previous entry in the last 6 hours
WITH recent AS (
    SELECT
        created,
        hostname,
        LAG(created) OVER (
            PARTITION BY hostname
            ORDER BY created
        ) AS previous_created
    FROM dhcp
    WHERE created >= strftime('%s', 'now') - 21600
)
SELECT
    datetime(created, 'unixepoch') AS timestamp,
    hostname,
    datetime(previous_created, 'unixepoch') AS previous_timestamp,
    created - previous_created AS seconds_between
FROM recent
WHERE created - previous_created <= 300
ORDER BY hostname, created;
*/

/*-- Show mac/hostnames with frequent entries in the last 6 hours
SELECT
    mac, hostname,
    COUNT(*) AS entries,
    MIN(datetime(created, 'unixepoch')) AS first_seen,
    MAX(datetime(created, 'unixepoch')) AS last_seen
FROM dhcp
WHERE created >= strftime('%s', 'now') - 21600
GROUP BY mac
HAVING COUNT(*) >= 10
ORDER BY entries DESC;
*/

// dhcp log files
func GetDailyCountsPerNetwork() ([]netcounts, error) {
	var items []netcounts
	const query = `SELECT site, 'Guests', COUNT(*) AS count, CAST(strftime('%s', day) AS INTEGER) AS theDate
	FROM (
	    SELECT DISTINCT site, mac, IP, strftime('%Y-%m-%d', created, 'unixepoch') as day
	      FROM dhcp
	      WHERE created > strftime('%s', 'now', '-30 days')
	)
	GROUP BY theDate
	ORDER BY theDate, site DESC LIMIT 30`

	// if m30 log files are working...
	// const query = `SELECT site, 'Guest+WKNC' AS network, COUNT(*),
	// 	strftime('%s', substr(date, 1, 4) || '-' || substr(date, 5, 2) || '-' || substr(date, 7, 2)) AS day
	// 	FROM m30online
	// 	WHERE date > strftime('%Y%m%d', 'now', '-30 days')
	// 	GROUP BY date`
	rows, err := db.Conn.Query(query)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	defer rows.Close()

	// Loop through rows, using Scan to assign column data to struct fields.
	for rows.Next() {
		var item netcounts
		err := rows.Scan(&item.site, &item.network, &item.count, &item.day)
		if err != nil {
			log.Println(err)
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		log.Println(err)
		return nil, err
	}

	return items, nil
}

func GetBaselineCounts() ([]netcounts, error) {
	var items []netcounts
	const query = `SELECT site, 'WKNC' AS network, COUNT(*) AS count,
		CAST(strftime('%s', substr(date, 1, 4) || '-' || substr(date, 5, 2) || '-' || substr(date, 7, 2)) AS INTEGER) AS timestamp
		FROM (
			SELECT DISTINCT O.date, O.mac, COALESCE(M.site,'WKNC') AS site FROM online O
			LEFT JOIN macs M ON O.mac=M.mac
			WHERE O.date > strftime('%Y%m%d', 'now', '-30 days')
		)
		GROUP BY site, timestamp
		ORDER BY site, timestamp DESC LIMIT 30`
	rows, err := db.Conn.Query(query)
	if err != nil {
		log.Println(err)
		return nil, err
	}
	defer rows.Close()

	// Loop through rows, using Scan to assign column data to struct fields.
	for rows.Next() {
		var item netcounts
		err := rows.Scan(&item.site, &item.network, &item.count, &item.day)
		if err != nil {
			log.Println(err)
			return nil, err
		}
		items = append(items, item)
	}

	if err = rows.Err(); err != nil {
		log.Println(err)
		return nil, err
	}

	return items, nil
}

func GetNetworkChartData() string {
	type chartData struct {
		Timestamps []int64   `json:"timestamps"`
		Baseline   []float64 `json:"baseline"`
		Dhcp       []float64 `json:"dhcp"`
	}

	data := chartData{
		Timestamps: make([]int64, 0, 30),
		Baseline:   make([]float64, 0, 30),
		Dhcp:       make([]float64, 0, 30),
	}

	mymap := make(map[int64]float64)
	items, err := GetDailyCountsPerNetwork()
	for _, item := range items {
		mymap[item.day] = float64(item.count)
	}

	items, err = GetBaselineCounts()
	for _, item := range items {
		data.Timestamps = append(data.Timestamps, item.day)
		data.Baseline = append(data.Baseline, float64(item.count))
		if val, ok := mymap[item.day]; !ok {
			data.Dhcp = append(data.Dhcp, float64(0.0))
		} else {
			data.Dhcp = append(data.Dhcp, val)
		}
	}

	// reverse the slices
	for left, right := 0, len(data.Timestamps)-1; left < right; left, right = left+1, right-1 {
		data.Timestamps[left], data.Timestamps[right] = data.Timestamps[right], data.Timestamps[left]
		data.Baseline[left], data.Baseline[right] = data.Baseline[right], data.Baseline[left]
		data.Dhcp[left], data.Dhcp[right] = data.Dhcp[right], data.Dhcp[left]
	}

	encoded, err := json.Marshal(data)
	if err != nil {
		log.Println(err)
		return ""
	}
	return string(encoded)
}
