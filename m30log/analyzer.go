package m30log

import (
	"bufio"
	"log"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Rule struct {
	Name           string
	Severity       string
	Pattern        *regexp.Regexp
	RepeatAt       int
	RepeatSeverity string
}

type Finding struct {
	Rule    Rule
	Count   int
	First   int
	Samples []string
}

func makeRule(name, severity, pattern string, repeatAt int, repeatSeverity string) Rule {
	return Rule{
		Name:           name,
		Severity:       severity,
		Pattern:        regexp.MustCompile("(?i)" + pattern),
		RepeatAt:       repeatAt,
		RepeatSeverity: repeatSeverity,
	}
}

var rules = []Rule{
	// Critical: memory exhaustion and kernel failures
	makeRule(
		"Out of memory / OOM killer",
		"CRITICAL",
		`invoked oom-killer|Out of memory:|oom-killer`,
		1, "",
	),
	makeRule(
		"Kernel crash or serious fault",
		"CRITICAL",
		`kernel panic|Oops:|BUG:|general protection fault|soft lockup|hard lockup|segfault`,
		1, "",
	),

	// High: memory and firmware problems
	makeRule(
		"Memory allocation failure",
		"HIGH",
		`page allocation failure|failed to allocate|allocation failed|alloc_pages.*fail`,
		1, "",
	),
	makeRule(
		"Wi-Fi firmware or driver failure",
		"HIGH",
		`firmware.*(crash|restart|fail)|`+`driver.*(crash|reset|fail)|`+`wlan.*(timeout|failed)|`+`NETDEV WATCHDOG`,
		1, "",
	),

	// Wi-Fi and mesh events
	makeRule(
		"Wi-Fi TxRateCheck reset",
		"MEDIUM",
		`TxRateCheck\(\).*Run Reset`,
		5, "HIGH",
	),
	makeRule(
		"Mesh peer or beacon timeout",
		"MEDIUM",
		`peer.*(timeout|disconnect|down)|`+`beacon.*timeout|`+`WDS.*(disconnect|down|timeout)`,
		3, "HIGH",
	),
	makeRule(
		"Wi-Fi deauthentication or disassociation",
		"LOW",
		`deauth|disassoc`,
		10, "MEDIUM",
	),

	// Ethernet problems
	makeRule(
		"Ethernet link changes or TX errors",
		"MEDIUM",
		`Link is Down|Link is Up|`+`TX timeout|transmit.*timeout|`+`CRC error|RX error`,
		4, "HIGH",
	),

	// DHCP problems
	makeRule(
		"DHCP NAK",
		"LOW",
		`DHCPNAK|DHCP NAK`,
		10, "MEDIUM",
	),
	makeRule(
		"DHCP address conflict",
		"HIGH",
		`address in use|duplicate IP|IP address conflict`,
		1, "",
	),
	makeRule(
		"DHCP failures",
		"MEDIUM",
		`DHCP.*(fail|timeout)|`+`no free leases|lease.*exhausted`,
		3, "HIGH",
	),

	// Network anomalies
	makeRule(
		"Martian destination",
		"LOW",
		`martian destination`,
		20, "HIGH",
	),
	makeRule(
		"Unexpected Wi-Fi client or WCID",
		"LOW",
		`Wrong Wcid|Peer_Vendor_Spec_Action:frame len check error`,
		50, "MEDIUM",
	),

	// Other potentially useful warnings
	makeRule(
		"Watchdog warning",
		"LOW",
		`watchdog.*(fail|error|not stop)`,
		3, "MEDIUM",
	),
	makeRule(
		"Process or service failure",
		"MEDIUM",
		`fail to read pid file|segmentation fault|process.*crash`,
		1, "",
	),
	// EasyMesh: topology inconsistencies and mesh management failures
	makeRule(
		"EasyMesh topology inconsistency",
		"ERROR",
		`check_role_fail|check_mesh_tpgy`,
		1, "",
	),

	makeRule(
		"EasyMesh daemon killed or restarted",
		"ERROR",
		`Kill EasyMeshDaemon|EasyMeshDaemon.*(kill|stop|restart)`,
		1, "",
	),

	// Wireless: loss of mesh access point beacons
	makeRule(
		"Wireless beacon loss",
		"WARNING",
		`ExtEventBeaconLostHandler|FW EVENT.*Reason 0x10|AP Beacon OFF`,
		1, "",
	),

	// Wireless: radio scanning activity
	makeRule(
		"Wireless channel scan",
		"INFO",
		`ApSiteSurveyNew_by_wdev|TakeChannelOpCharge|scan_ch_restore|SCAN DONE`,
		1, "",
	),

	// Kernel/network: unusual IPv4 packets
	makeRule(
		"Kernel martian destination packet",
		"WARNING",
		`martian destination`,
		1, "",
	),

	// IPv6/network configuration
	makeRule(
		"Invalid IPv6 interface configuration",
		"WARNING",
		`mDNS_RegisterInterface.*(invalid|mask)|invalid.*IPv6.*mask`,
		1, "",
	),

	// Firmware update communication
	makeRule(
		"Firmware update socket communication failure",
		"WARNING",
		`socket_can_send.*fota`,
		1, "",
	),
	// EasyMesh: topology inconsistencies and mesh management failures
	makeRule(
		"EasyMesh topology inconsistency",
		"ERROR",
		`check_role_fail|check_mesh_tpgy`,
		1, "",
	),

	makeRule(
		"EasyMesh daemon killed or restarted",
		"ERROR",
		`Kill EasyMeshDaemon|EasyMeshDaemon.*(kill|stop|restart)`,
		1, "",
	),

	// Wireless: loss of mesh access point beacons
	makeRule(
		"Wireless beacon loss",
		"WARNING",
		`ExtEventBeaconLostHandler|FW EVENT.*Reason 0x10|AP Beacon OFF`,
		1, "",
	),

	// Wireless: radio scanning activity
	makeRule(
		"Wireless channel scan",
		"INFO",
		`ApSiteSurveyNew_by_wdev|TakeChannelOpCharge|scan_ch_restore|SCAN DONE`,
		1, "",
	),

	// Kernel/network: unusual IPv4 packets
	makeRule(
		"Kernel martian destination packet",
		"WARNING",
		`martian destination`,
		1, "",
	),

	// IPv6/network configuration
	makeRule(
		"Invalid IPv6 interface configuration",
		"WARNING",
		`mDNS_RegisterInterface.*(invalid|mask)|invalid.*IPv6.*mask`,
		1, "",
	),

	// Firmware update communication
	makeRule(
		"Firmware update socket communication failure",
		"WARNING",
		`socket_can_send.*fota`,
		1, "",
	),
}

var severityRank = map[string]int{
	"LOW":      4,
	"MEDIUM":   3,
	"HIGH":     2,
	"CRITICAL": 1,
}

func effectiveSeverity(f Finding) string {
	if f.Rule.RepeatAt > 0 &&
		f.Count >= f.Rule.RepeatAt &&
		f.Rule.RepeatSeverity != "" {
		return f.Rule.RepeatSeverity
	}
	return f.Rule.Severity
}

func Analyse(filename string) ([]M30status, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	findings := make(map[string]*Finding)

	scanner := bufio.NewScanner(file)

	// Allow for unusually long log lines.
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

	lineNumber := 0

	for scanner.Scan() {
		lineNumber++
		line := scanner.Text()

		for _, rule := range rules {
			if !rule.Pattern.MatchString(line) {
				continue
			}

			f := findings[rule.Name]
			if f == nil {
				f = &Finding{
					Rule:  rule,
					First: lineNumber,
				}
				findings[rule.Name] = f
			}

			f.Count++

			// Keep a few examples for investigation.
			if len(f.Samples) < 3 {
				f.Samples = append(f.Samples, line)
			}

			// Only assign the first matching rule to a line.
			break
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, err
	}

	return buildFindings(findings, filename)
}

func buildFindings(findings map[string]*Finding, filename string) ([]M30status, error) {
	var items []M30status
	var list []*Finding

	// Make filename as the report group, 20261127_09.log -> 2026112709
	// Use regex to remove all non-digit characters from the filename
	re := regexp.MustCompile(`[^\d]`)
	report, err := strconv.Atoi(re.ReplaceAllString(filename, ""))
	if err != nil || report == 0 {
		log.Println(err)
	}
	if report == 0 {
		now := time.Now().UTC()
		report = now.Year()*1000000 + int(now.Month())*10000 + now.Day()*100 + now.Hour()
	}

	// Sort the findings by severity and count, and prepare the report records
	for _, f := range findings {
		list = append(list, f)
	}

	sort.Slice(list, func(i, j int) bool {
		si := severityRank[effectiveSeverity(*list[i])]
		sj := severityRank[effectiveSeverity(*list[j])]

		if si != sj {
			return si < sj
		}
		return list[i].Count > list[j].Count
	})

	if len(list) == 0 {
		return nil, nil
	}

	for _, f := range list {
		var item M30status
		item.Report = report
		item.Title = f.Rule.Name
		item.Severity = severityRank[effectiveSeverity(*f)]
		item.Occurances = f.Count
		item.Occurs = f.First

		for i, sample := range f.Samples {
			switch i {
			case 0:
				item.Sample1 = strings.TrimSpace(sample)
			case 1:
				item.Sample2 = strings.TrimSpace(sample)
			case 2:
				item.Sample3 = strings.TrimSpace(sample)
			}
		}
		items = append(items, item)
	}

	return items, nil
}
