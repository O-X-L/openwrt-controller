package monitor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"strconv"
	"strings"

	tasks_mgmt "controller/internal/tasks/mgmt"
)

// Parse turns a finished monitoring-task's raw output into a structured JSON
// string (Vision.md's "Gathering device-stats").
func Parse(monitorType, output string) (string, error) {
	switch monitorType {
	case TypeCPULoad:
		return parseCPULoad(output)
	case TypeRAMUsage:
		return parseRAMUsage(output)
	case TypeDiskUsageMain, TypeDiskUsageTmp:
		return parseDiskUsage(output)
	case TypeNetworkLoad:
		return parseNetworkLoad(output)
	case TypeHardwareModel:
		return parseHardwareModel(output)
	case TypeMACAddress:
		return parseMACAddress(output)
	case TypeCPUCores:
		return parseCPUCores(output)
	case TypeIPAddresses:
		return parseIPAddresses(output)
	case TypeInstalledPackages:
		return parseInstalledPackages(output)
	case TypeWifiClients:
		return parseWifiClients(output)
	default:
		return "", fmt.Errorf("monitor: unknown monitor type %q", monitorType)
	}
}

// parseCPULoad parses /proc/loadavg's "0.15 0.10 0.05 1/123 4567" format.
func parseCPULoad(output string) (string, error) {
	fields := strings.Fields(output)
	if len(fields) < 3 {
		return "", fmt.Errorf("monitor: unexpected loadavg output %q", output)
	}

	load1, err1 := strconv.ParseFloat(fields[0], 64)
	load5, err2 := strconv.ParseFloat(fields[1], 64)
	load15, err3 := strconv.ParseFloat(fields[2], 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return "", fmt.Errorf("monitor: failed to parse loadavg output %q", output)
	}

	return marshal(map[string]any{"load1": load1, "load5": load5, "load15": load15})
}

// parseRAMUsage parses /proc/meminfo's "Key: 12345 kB" lines. Values are already
// in KB; "used" is derived like `free` does it (total minus available).
func parseRAMUsage(output string) (string, error) {
	fields := map[string]int64{}
	for _, line := range strings.Split(output, "\n") {
		key, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		valueFields := strings.Fields(rest)
		if len(valueFields) == 0 {
			continue
		}
		v, err := strconv.ParseInt(valueFields[0], 10, 64)
		if err != nil {
			continue
		}
		fields[strings.TrimSpace(key)] = v
	}

	total, ok := fields["MemTotal"]
	if !ok {
		return "", fmt.Errorf("monitor: unexpected meminfo output %q", output)
	}

	free := fields["MemFree"]
	buffers := fields["Buffers"]
	cached := fields["Cached"]

	// MemAvailable is missing on kernels older than 3.14 - approximate it
	// the same way `free` used to, from free+buffers+cached.
	available, ok := fields["MemAvailable"]
	if !ok {
		available = free + buffers + cached
	}

	used := total - available
	values := map[string]any{
		"total_kb":     total,
		"free_kb":      free,
		"available_kb": available,
		"buffers_kb":   buffers,
		"cached_kb":    cached,
		"used_kb":      used,
	}
	if total > 0 {
		values["used_percent"] = round2(float64(used) / float64(total) * 100)
	}

	return marshal(values)
}

// parseDiskUsage parses `df -P <path>`'s POSIX-format output, e.g.:
//
//	Filesystem     1024-blocks   Used Available Capacity Mounted on
//	overlay             102400  20480     81920      20% /
func parseDiskUsage(output string) (string, error) {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	if len(lines) < 2 {
		return "", fmt.Errorf("monitor: unexpected df output %q", output)
	}

	fields := strings.Fields(lines[len(lines)-1])
	if len(fields) < 6 {
		return "", fmt.Errorf("monitor: unexpected df output line %q", lines[len(lines)-1])
	}

	totalKB, err1 := strconv.ParseInt(fields[1], 10, 64)
	usedKB, err2 := strconv.ParseInt(fields[2], 10, 64)
	availKB, err3 := strconv.ParseInt(fields[3], 10, 64)
	usedPercent, err4 := strconv.ParseInt(strings.TrimSuffix(fields[4], "%"), 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		return "", fmt.Errorf("monitor: failed to parse df output line %q", lines[len(lines)-1])
	}

	return marshal(map[string]any{
		"total_kb":     totalKB,
		"used_kb":      usedKB,
		"available_kb": availKB,
		"used_percent": usedPercent,
	})
}

// netLoadFieldIndex maps each stored counter to its column in /proc/net/dev's
// per-interface fields (after the "<iface>:" prefix), per the kernel's fixed layout:
//
//	Inter-|   Receive                                                |  Transmit
//	 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
//	    lo:    1296      16    0    0    0     0          0         0     1296      16    0    0    0     0       0          0
//	  eth0: 1234567    5678    0    0    0     0          0         0   234567    3456    0    0    0     0       0          0
//
// Beyond throughput, these indicate a flaky link (rx_frame) or drops under load
// (rx/tx_drop, rx/tx_fifo).
var netLoadFieldIndex = map[string]int{
	"rx_bytes":   0,
	"rx_packets": 1,
	"rx_errs":    2,
	"rx_drop":    3,
	"rx_fifo":    4,
	"rx_frame":   5,
	"tx_bytes":   8,
	"tx_packets": 9,
	"tx_errs":    10,
	"tx_drop":    11,
	"tx_fifo":    12,
	"tx_carrier": 14,
}

// ParseNetworkCounters parses /proc/net/dev (see netLoadFieldIndex) into
// per-interface, per-field cumulative counters - raw since-boot counters, not a
// rate (see NetworkRate). lo is skipped; splitting on ":" first is what makes a
// long interface name (e.g. "br-lan") parse the same as a short one.
func ParseNetworkCounters(output string) (map[string]map[string]int64, error) {
	interfaces := map[string]map[string]int64{}
	for _, line := range strings.Split(output, "\n") {
		name, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		name = strings.TrimSpace(name)
		if name == "" || name == "lo" {
			continue
		}

		fields := strings.Fields(rest)
		if len(fields) < 16 {
			continue
		}

		values := map[string]int64{}
		valid := true
		for key, idx := range netLoadFieldIndex {
			v, err := strconv.ParseInt(fields[idx], 10, 64)
			if err != nil {
				valid = false
				break
			}
			values[key] = v
		}
		if !valid {
			continue
		}

		interfaces[name] = values
	}

	if len(interfaces) == 0 {
		return nil, fmt.Errorf("monitor: unexpected /proc/net/dev output %q", output)
	}

	return interfaces, nil
}

// parseNetworkLoad is Parse(TypeNetworkLoad)'s entry point - the raw
// per-interface counters, serialized. The gauge the backend actually stores
// is computed from these counters by mqttservice.recordNetworkLoad, not here.
func parseNetworkLoad(output string) (string, error) {
	counters, err := ParseNetworkCounters(output)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(counters)
	return string(b), err
}

// parseHardwareModel picks "model" and "release.version" out of `ubus call system
// board`'s own JSON (ubus already emits JSON, unlike every other parser here).
// Re-emitted through marshal to keep Parse's contract: a small, predictable object.
func parseHardwareModel(output string) (string, error) {
	var board struct {
		Model   string `json:"model"`
		Release struct {
			Version string `json:"version"`
		} `json:"release"`
	}
	if err := json.Unmarshal([]byte(output), &board); err != nil {
		return "", fmt.Errorf("monitor: invalid `ubus call system board` output %q: %w", output, err)
	}
	if board.Model == "" {
		return "", fmt.Errorf("monitor: `ubus call system board` output has no \"model\" field: %q", output)
	}
	return marshal(map[string]any{"model": board.Model, "firmware_version": board.Release.Version})
}

// parseMACAddress reads a MAC-address file's text ("AA:BB:CC:DD:EE:FF\n"; separators
// ":" or "-" or absent) and re-emits it lowercase, colon-separated. Anything else is
// rejected rather than stored as the device's identity.
func parseMACAddress(output string) (string, error) {
	text := strings.TrimSpace(output)
	if len(text) == 12 { // "aabbccddeeff": some boards print no separators
		text = text[0:2] + ":" + text[2:4] + ":" + text[4:6] + ":" + text[6:8] + ":" + text[8:10] + ":" + text[10:12]
	}
	hw, err := net.ParseMAC(text)
	if err != nil || len(hw) != 6 {
		return "", fmt.Errorf("monitor: %q is not a MAC address", output)
	}
	if bytes.Equal(hw, make([]byte, 6)) {
		return "", fmt.Errorf("monitor: refusing the all-zero MAC address")
	}
	return marshal(map[string]any{"mac": hw.String()})
}

// maxCPUCores is far beyond any router; a larger number is garbage, not a CPU count.
const maxCPUCores = 512

// parseCPUCores reads the output of `grep -c '^processor' /proc/cpuinfo`: one
// whole number, at least 1.
func parseCPUCores(output string) (string, error) {
	n, err := strconv.Atoi(strings.TrimSpace(output))
	if err != nil || n < 1 || n > maxCPUCores {
		return "", fmt.Errorf("monitor: %q is not a CPU count", output)
	}
	return marshal(map[string]any{"cores": n})
}

func round2(f float64) float64 {
	return float64(int64(f*100)) / 100
}

// WifiClientInfo is one connected client's MAC address and signal (dBm).
type WifiClientInfo struct {
	MAC    string
	Signal int
}

// WifiSSIDInfo is one Master wireless interface's SSID×band and its connected
// clients - the live names as reported by the device, not the server's
// configured state (a deleted-but-unapplied or unmanaged SSID shows up here
// too).
type WifiSSIDInfo struct {
	SSID    string
	Band    string // "2g" | "5g" | "6g"
	Clients []WifiClientInfo
}

// ParseWifiClientsDetail parses wifiClientsCommand's output - one "===" block per
// wireless interface: its `iwinfo info` (ESSID/Mode/Channel) then its `iwinfo assoclist`
// (one "MAC -NN dBm ..." line per client), separated by a blank line:
//
//	===
//	phy0-ap0 ESSID: "Rath-Home"
//	         Mode: Master  Channel: 1 (2.412 GHz)  HT Mode: null
//	         ...
//	         Supports VAPs: yes  PHY name: phy0
//
//	90:70:69:4F:86:50  -69 dBm / -101 dBm (SNR 32)  590 ms ago
//
// Only Master interfaces are returned (a STA uplink has no clients); a Master SSID
// with no clients is kept with an empty Clients slice for a zero count.
func ParseWifiClientsDetail(output string) ([]WifiSSIDInfo, error) {
	var result []WifiSSIDInfo
	var cur *WifiSSIDInfo
	mode := ""

	flush := func() {
		if cur != nil && mode == "Master" && (cur.SSID != "" || len(cur.Clients) > 0) {
			result = append(result, *cur)
		}
		cur = nil
		mode = ""
	}

	for _, line := range strings.Split(output, "\n") {
		if strings.TrimSpace(line) == "===" {
			flush()
			continue
		}

		if fields := strings.Fields(line); len(fields) >= 3 && fields[2] == "dBm" {
			if _, err := net.ParseMAC(fields[0]); err == nil {
				if sig, err := strconv.Atoi(fields[1]); err == nil {
					if cur == nil {
						cur = &WifiSSIDInfo{}
					}
					cur.Clients = append(cur.Clients, WifiClientInfo{MAC: fields[0], Signal: sig})
				}
			}
			continue
		}

		if strings.Contains(line, "ESSID:") {
			if ssid := extractQuotedValue(line, "ESSID:"); ssid != "" {
				if cur == nil {
					cur = &WifiSSIDInfo{}
				}
				cur.SSID = ssid
			}
			continue
		}
		// Mode and Channel share one line ("Mode: Master  Channel: 1
		// (2.412 GHz)  HT Mode: null"), so neither may `continue` - both run.
		if strings.Contains(line, "Mode:") {
			mode = fieldValue(line, "Mode:")
		}
		if strings.Contains(line, "Channel:") {
			if b := bandFromChannelLine(line); b != "" {
				if cur == nil {
					cur = &WifiSSIDInfo{}
				}
				cur.Band = b
			}
		}
	}
	flush()
	return result, nil
}

// WifiClientsTotal marshals the whole device's client count + signal stats
// from a detailed parse - the sum over every SSID×band. The "total" that used
// to be stored in the flat stats table; kept as a parsing utility.
func WifiClientsTotal(ssids []WifiSSIDInfo) (string, error) {
	count := 0
	sum := 0.0
	min := math.Inf(1)
	max := math.Inf(-1)
	for _, s := range ssids {
		for _, c := range s.Clients {
			count++
			v := float64(c.Signal)
			sum += v
			if v < min {
				min = v
			}
			if v > max {
				max = v
			}
		}
	}
	values := map[string]any{"count": count}
	if count > 0 {
		values["signal_avg"] = round2(sum / float64(count))
		values["signal_max"] = max
		values["signal_min"] = min
	}
	return marshal(values)
}

// extractQuotedValue returns the double-quoted value following key in line
// (e.g. key="ESSID:", line=`phy0-ap0 ESSID: "Rath-Home"` -> "Rath-Home"),
// or "" if there is none.
func extractQuotedValue(line, key string) string {
	idx := strings.Index(line, key)
	if idx < 0 {
		return ""
	}
	rest := line[idx+len(key):]
	i := strings.Index(rest, `"`)
	if i < 0 {
		return ""
	}
	j := strings.Index(rest[i+1:], `"`)
	if j < 0 {
		return ""
	}
	return rest[i+1 : i+1+j]
}

// fieldValue returns the whitespace-separated token after key in line
// (e.g. key="Mode:", line=`Mode: Master  Channel: ...` -> "Master"), or "".
func fieldValue(line, key string) string {
	idx := strings.Index(line, key)
	if idx < 0 {
		return ""
	}
	rest := strings.Fields(line[idx+len(key):])
	if len(rest) == 0 {
		return ""
	}
	return rest[0]
}

// bandFromChannelLine derives "2g"/"5g"/"6g" from a line like
// "Mode: Master  Channel: 1 (2.412 GHz)  HT Mode: null" (from the frequency,
// which is unambiguous - never the interface/radio name). Empty if the line
// carries no usable frequency (e.g. a down radio's "Channel: unknown").
func bandFromChannelLine(line string) string {
	i := strings.Index(line, "(")
	if i < 0 {
		return ""
	}
	j := strings.Index(line[i:], "GHz")
	if j < 0 {
		return ""
	}
	freq, err := strconv.ParseFloat(strings.TrimSpace(line[i+1:i+j]), 64)
	if err != nil {
		return ""
	}
	switch {
	case freq < 3:
		return "2g"
	case freq < 6:
		return "5g"
	default:
		return "6g"
	}
}

// parseWifiClients is Parse's TypeWifiClients branch: the whole device's
// total count + signal stats, derived from the detailed parse.
func parseWifiClients(output string) (string, error) {
	ssids, err := ParseWifiClientsDetail(output)
	if err != nil {
		return "", err
	}
	return WifiClientsTotal(ssids)
}

func marshal(v map[string]any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// parseIPAddresses reads `ip -o addr show scope global` into
// {"addresses":[{"interface","address","prefix","family"}]}. A device with no global
// address is not an error, but text with no address line (a failing command) is -
// so it never wipes the stored addresses.
func parseIPAddresses(output string) (string, error) {
	type entry struct {
		Interface string `json:"interface"`
		Address   string `json:"address"`
		Prefix    int    `json:"prefix,omitempty"`
		Family    string `json:"family"`
	}
	addresses := []entry{}
	seenText := false
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		seenText = true
		for i, f := range fields {
			if (f != "inet" && f != "inet6") || i+1 >= len(fields) || i < 2 {
				continue
			}
			ifname := strings.TrimSuffix(fields[1], ":")
			if at := strings.Index(ifname, "@"); at >= 0 {
				ifname = ifname[:at]
			}
			addr, prefix, _ := strings.Cut(fields[i+1], "/")
			ip := net.ParseIP(addr)
			if ip == nil || ifname == "" {
				break
			}
			e := entry{Interface: ifname, Address: ip.String(), Family: "ipv4"}
			if f == "inet6" {
				e.Family = "ipv6"
			}
			if n, err := strconv.Atoi(prefix); err == nil {
				e.Prefix = n
			}
			addresses = append(addresses, e)
			break
		}
	}
	if seenText && len(addresses) == 0 && !strings.Contains(output, "inet") {
		return "", fmt.Errorf("monitor: unexpected ip output %q", output)
	}
	b, err := json.Marshal(map[string]any{"addresses": addresses})
	return string(b), err
}

// parseInstalledPackages reads `apk list --installed | cut -d ' ' -f1` (one
// "name-version" per line) into {"packages":[{"name","version"}]}. A package
// name and version can both contain '-', so each line is split at the first '-'
// immediately followed by a digit (apk versions always start with a digit).
// Lines that don't split are skipped; output with no parseable package line (a
// failing command) is an error, so a bad report never wipes the stored inventory.
func parseInstalledPackages(output string) (string, error) {
	type pkg struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	pkgs := []pkg{}
	seen := false
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		seen = true
		name, version := tasks_mgmt.SplitPackageVersion(line)
		if name == "" {
			continue
		}
		pkgs = append(pkgs, pkg{Name: name, Version: version})
	}
	if seen && len(pkgs) == 0 {
		return "", fmt.Errorf("monitor: unexpected apk list output %q", output)
	}
	b, err := json.Marshal(map[string]any{"packages": pkgs})
	return string(b), err
}
