package monitor

import (
	"encoding/json"
	"testing"

	"controller/internal/config/openwrt_models"
	"controller/internal/types"
)

func TestParseCPULoad(t *testing.T) {
	got, err := Parse(TypeCPULoad, "0.15 0.10 0.05 1/123 4567\n")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var values map[string]float64
	if err := json.Unmarshal([]byte(got), &values); err != nil {
		t.Fatalf("result is not valid JSON: %v (%s)", err, got)
	}
	if values["load1"] != 0.15 || values["load5"] != 0.10 || values["load15"] != 0.05 {
		t.Errorf("unexpected values: %+v", values)
	}
}

func TestParseCPULoadInvalid(t *testing.T) {
	if _, err := Parse(TypeCPULoad, "not-a-loadavg-line"); err == nil {
		t.Fatalf("expected error for malformed loadavg output")
	}
}

func TestParseRAMUsage(t *testing.T) {
	output := "MemTotal:         131072 kB\n" +
		"MemFree:           60000 kB\n" +
		"MemAvailable:      80000 kB\n" +
		"Buffers:            2000 kB\n" +
		"Cached:            24072 kB\n" +
		"SwapTotal:             0 kB\n" +
		"SwapFree:              0 kB\n"

	got, err := Parse(TypeRAMUsage, output)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var values map[string]float64
	if err := json.Unmarshal([]byte(got), &values); err != nil {
		t.Fatalf("result is not valid JSON: %v (%s)", err, got)
	}
	if values["total_kb"] != 131072 || values["free_kb"] != 60000 || values["available_kb"] != 80000 {
		t.Errorf("unexpected values: %+v", values)
	}
	wantUsed := 131072.0 - 80000.0
	if values["used_kb"] != wantUsed {
		t.Errorf("expected used_kb %v, got %v", wantUsed, values["used_kb"])
	}
	wantPercent := wantUsed / 131072.0 * 100
	if diff := values["used_percent"] - wantPercent; diff > 0.01 || diff < -0.01 {
		t.Errorf("expected used_percent ~%.2f, got %v", wantPercent, values["used_percent"])
	}
}

func TestParseRAMUsageWithoutMemAvailableApproximates(t *testing.T) {
	// Kernels older than 3.14 don't report MemAvailable at all.
	output := "MemTotal:         131072 kB\n" +
		"MemFree:           50000 kB\n" +
		"Buffers:            2000 kB\n" +
		"Cached:            28000 kB\n"

	got, err := Parse(TypeRAMUsage, output)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var values map[string]float64
	if err := json.Unmarshal([]byte(got), &values); err != nil {
		t.Fatalf("result is not valid JSON: %v (%s)", err, got)
	}
	wantAvailable := 50000.0 + 2000.0 + 28000.0
	if values["available_kb"] != wantAvailable {
		t.Errorf("expected approximated available_kb %v, got %v", wantAvailable, values["available_kb"])
	}
}

func TestParseRAMUsageInvalid(t *testing.T) {
	if _, err := Parse(TypeRAMUsage, "garbage output"); err == nil {
		t.Fatalf("expected error for malformed meminfo output")
	}
}

func TestParseDiskUsage(t *testing.T) {
	output := "Filesystem     1024-blocks   Used Available Capacity Mounted on\n" +
		"overlay             102400  20480     81920      20% /\n"

	got, err := Parse(TypeDiskUsageMain, output)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var values map[string]float64
	if err := json.Unmarshal([]byte(got), &values); err != nil {
		t.Fatalf("result is not valid JSON: %v (%s)", err, got)
	}
	if values["total_kb"] != 102400 || values["used_kb"] != 20480 || values["available_kb"] != 81920 || values["used_percent"] != 20 {
		t.Errorf("unexpected values: %+v", values)
	}
}

func TestParseDiskUsageInvalid(t *testing.T) {
	if _, err := Parse(TypeDiskUsageMain, "no data here"); err == nil {
		t.Fatalf("expected error for malformed df output")
	}
}

func TestParseDiskUsageTmpUsesSameParserAsDiskUsage(t *testing.T) {
	output := "Filesystem     1024-blocks   Used Available Capacity Mounted on\n" +
		"tmpfs                32768   1024     31744       3% /tmp\n"

	got, err := Parse(TypeDiskUsageTmp, output)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var values map[string]float64
	if err := json.Unmarshal([]byte(got), &values); err != nil {
		t.Fatalf("result is not valid JSON: %v (%s)", err, got)
	}
	if values["total_kb"] != 32768 || values["used_kb"] != 1024 || values["available_kb"] != 31744 || values["used_percent"] != 3 {
		t.Errorf("unexpected values: %+v", values)
	}
}

func TestParseNetworkLoad(t *testing.T) {
	// Distinct, non-zero values for every field (rather than all-zero
	// counters) so this actually proves each one is read from its own
	// column, not just present-but-coincidentally-right.
	output := "Inter-|   Receive                                                |  Transmit\n" +
		" face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed\n" +
		"    lo:    1296      16    0    0    0     0          0         0     1296      16    0    0    0     0       0          0\n" +
		"  eth0: 1234567    5678    1    2    3     4          0        10   234567    3456    5    6    7     8       9          0\n"

	got, err := Parse(TypeNetworkLoad, output)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var values map[string]map[string]float64
	if err := json.Unmarshal([]byte(got), &values); err != nil {
		t.Fatalf("result is not valid JSON: %v (%s)", err, got)
	}

	if _, ok := values["lo"]; ok {
		t.Errorf("expected loopback to be excluded, got %+v", values)
	}

	eth0, ok := values["eth0"]
	if !ok {
		t.Fatalf("expected an 'eth0' entry, got %+v", values)
	}
	want := map[string]float64{
		"rx_bytes": 1234567, "rx_packets": 5678, "rx_errs": 1, "rx_drop": 2, "rx_fifo": 3, "rx_frame": 4,
		"tx_bytes": 234567, "tx_packets": 3456, "tx_errs": 5, "tx_drop": 6, "tx_fifo": 7, "tx_carrier": 9,
	}
	for key, wantVal := range want {
		if eth0[key] != wantVal {
			t.Errorf("expected %s=%v, got %v (full: %+v)", key, wantVal, eth0[key], eth0)
		}
	}
	if len(eth0) != len(want) {
		t.Errorf("expected exactly %d fields, got %d: %+v", len(want), len(eth0), eth0)
	}
}

func TestParseNetworkLoadInvalid(t *testing.T) {
	if _, err := Parse(TypeNetworkLoad, "no interfaces here"); err == nil {
		t.Fatalf("expected error for malformed /proc/net/dev output")
	}
}

func TestParseNetworkLoadOnlyLoopbackIsInvalid(t *testing.T) {
	output := "Inter-|   Receive                                                |  Transmit\n" +
		" face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed\n" +
		"    lo:    1296      16    0    0    0     0          0         0     1296      16    0    0    0     0       0          0\n"

	if _, err := Parse(TypeNetworkLoad, output); err == nil {
		t.Fatalf("expected error when only loopback is present")
	}
}

func TestParseUnknownType(t *testing.T) {
	if _, err := Parse("not-a-real-monitor-type", "irrelevant"); err == nil {
		t.Fatalf("expected error for unknown monitor type")
	}
}

func TestIsValidType(t *testing.T) {
	for _, valid := range []string{TypeCPULoad, TypeRAMUsage, TypeDiskUsageMain, TypeDiskUsageTmp, TypeNetworkLoad} {
		if !IsValidType(valid) {
			t.Errorf("expected %q to be valid", valid)
		}
	}
	if IsValidType("bogus") {
		t.Errorf("expected 'bogus' to be invalid")
	}
}

func TestIsValidTypeExcludesHardwareModel(t *testing.T) {
	// hardware-model is a real Tasks entry (dispatched on schedule), but
	// never written to the stats table - the last-N-stats read API must
	// never claim to support querying it.
	if IsValidType(TypeHardwareModel) {
		t.Errorf("expected %q to be excluded from IsValidType", TypeHardwareModel)
	}
}

func TestParseHardwareModel(t *testing.T) {
	output := `{"kernel":"5.15.150","hostname":"OpenWrt","model":"Zyxel NWA50AX","board_name":"zyxel,nwa50ax"}`
	got, err := Parse(TypeHardwareModel, output)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var values map[string]string
	if err := json.Unmarshal([]byte(got), &values); err != nil {
		t.Fatalf("result is not valid JSON: %v (%s)", err, got)
	}
	if values["model"] != "Zyxel NWA50AX" {
		t.Errorf("expected model %q, got %+v", "Zyxel NWA50AX", values)
	}
}

func TestParseHardwareModelInvalidJSON(t *testing.T) {
	if _, err := Parse(TypeHardwareModel, "not-json"); err == nil {
		t.Fatalf("expected error for malformed ubus output")
	}
}

func TestParseHardwareModelMissingModelField(t *testing.T) {
	if _, err := Parse(TypeHardwareModel, `{"kernel":"5.15.150"}`); err == nil {
		t.Fatalf("expected error when the \"model\" field is missing")
	}
}

func TestIsValidTypeExcludesMACAddress(t *testing.T) {
	if IsValidType(TypeMACAddress) {
		t.Errorf("expected %q to be excluded from IsValidType", TypeMACAddress)
	}
}

func TestParseMACAddressNormalizes(t *testing.T) {
	for in, want := range map[string]string{
		"AA:BB:CC:DD:EE:FF\n":  "aa:bb:cc:dd:ee:ff",
		"  aa:bb:cc:dd:ee:ff ": "aa:bb:cc:dd:ee:ff",
		"AA-BB-CC-DD-EE-FF":    "aa:bb:cc:dd:ee:ff",
		"AABBCCDDEEFF\n":       "aa:bb:cc:dd:ee:ff",
	} {
		got, err := Parse(TypeMACAddress, in)
		if err != nil {
			t.Fatalf("%q: unexpected error: %v", in, err)
		}
		var values map[string]string
		if err := json.Unmarshal([]byte(got), &values); err != nil {
			t.Fatalf("%q: result is not valid JSON: %v", in, err)
		}
		if values["mac"] != want {
			t.Errorf("%q: expected %q, got %+v", in, want, values)
		}
	}
}

func TestParseMACAddressRejectsGarbage(t *testing.T) {
	for name, in := range map[string]string{
		"empty":        "",
		"cat error":    "cat: can't open '/sys/class/net/eth0/address': No such file or directory",
		"too short":    "aa:bb:cc",
		"eui-64":       "aa:bb:cc:dd:ee:ff:00:11",
		"all zero":     "00:00:00:00:00:00",
		"binary bytes": "\x00\x1a\x2b\x3c\x4d\x5e",
	} {
		if _, err := Parse(TypeMACAddress, in); err == nil {
			t.Errorf("%s: expected an error for %q", name, in)
		}
	}
}

func TestMACAddressCommandFollowsTheLinkedModel(t *testing.T) {
	dsa := "OWRT-Controller Test AP (DSA, 1 NIC)"
	if got := macAddressCommand(types.Device{Model: &dsa}); got != "cat "+openwrt_models.DummyMACAddressFile {
		t.Errorf("the dummy models read their own controlled file, got %q", got)
	}

	// A model that names no file at all falls back to the default.
	var plain string
	for _, models := range openwrt_models.Manufacturers {
		for name, m := range models {
			if m.MACAddressFile == "" {
				plain = name
			}
		}
	}
	if plain == "" {
		t.Log("every model names its own MAC file - nothing to test the default against")
	} else if got := macAddressCommand(types.Device{Model: &plain}); got != "cat "+DefaultMACAddressFile {
		t.Errorf("a model without its own file uses the default, got %q", got)
	}
	// A model that names its own file: any MikroTik entry.
	var mikrotik string
	for name, m := range openwrt_models.MIKROTIK {
		if m.MACAddressFile != "" {
			mikrotik = name
			break
		}
	}
	if mikrotik == "" {
		t.Skip("no model with its own MAC address file")
	}
	want := "cat " + openwrt_models.MIKROTIK[mikrotik].MACAddressFile
	if got := macAddressCommand(types.Device{Model: &mikrotik}); got != want {
		t.Errorf("expected the model's own file %q, got %q", want, got)
	}
}

func TestMACAddressCommandSkipsUnlinkedAndUnsupportedDevices(t *testing.T) {
	if got := macAddressCommand(types.Device{}); got != "" {
		t.Errorf("an unlinked device must be skipped (the file depends on the model), got %q", got)
	}
	unknown := "no such model"
	if got := macAddressCommand(types.Device{Model: &unknown}); got != "" {
		t.Errorf("an unsupported model must be skipped, got %q", got)
	}
}

func TestIdentityTasksAreMissingOnlyUntilTheyHaveAValue(t *testing.T) {
	model := "OWRT-Controller Test AP (DSA, 1 NIC)"
	byType := map[string]MonitoringTask{}
	for _, task := range Tasks {
		byType[task.Type] = task
	}

	hw := byType[TypeHardwareModel]
	if hw.Refresh != FirmwareRefreshInterval || hw.Missing == nil {
		t.Fatalf("hardware-model must be an identity task with an hourly refresh (it carries the firmware version), got %+v", hw)
	}
	if !hw.Missing(types.Device{}) || hw.Missing(types.Device{Model: &model}) {
		t.Errorf("hardware-model is missing exactly while no model is linked")
	}

	mac := byType[TypeMACAddress]
	if mac.Refresh != IdentityRefreshInterval || mac.Missing == nil || mac.CommandFor == nil {
		t.Fatalf("mac-address must be an identity task with a per-device command, got %+v", mac)
	}
	if mac.Missing(types.Device{}) {
		t.Errorf("mac-address must not be asked for before the model is linked")
	}
	if !mac.Missing(types.Device{Model: &model}) {
		t.Errorf("mac-address is missing for a linked device without one")
	}
	if mac.Missing(types.Device{Model: &model, MACAddress: "aa:bb:cc:dd:ee:ff"}) {
		t.Errorf("mac-address is not missing once stored")
	}
}

func TestIsValidTypeExcludesCPUCores(t *testing.T) {
	if IsValidType(TypeCPUCores) {
		t.Errorf("expected %q to be excluded from IsValidType", TypeCPUCores)
	}
}

func TestParseCPUCores(t *testing.T) {
	for in, want := range map[string]float64{"4\n": 4, "1": 1, "  2 \n": 2, "512": 512} {
		got, err := Parse(TypeCPUCores, in)
		if err != nil {
			t.Fatalf("%q: unexpected error: %v", in, err)
		}
		var values map[string]float64
		if err := json.Unmarshal([]byte(got), &values); err != nil {
			t.Fatalf("%q: result is not valid JSON: %v", in, err)
		}
		if values["cores"] != want {
			t.Errorf("%q: expected %v cores, got %+v", in, want, values)
		}
	}
}

func TestParseCPUCoresRejectsGarbage(t *testing.T) {
	for name, in := range map[string]string{
		"empty":         "",
		"zero":          "0", // grep -c with no match (it also exits 1)
		"negative":      "-1",
		"text":          "four",
		"two numbers":   "4 4",
		"error message": "grep: /proc/cpuinfo: No such file or directory",
		"absurd":        "100000",
		"decimal":       "2.5",
	} {
		if _, err := Parse(TypeCPUCores, in); err == nil {
			t.Errorf("%s: expected an error for %q", name, in)
		}
	}
}

func TestCPUCoresIsAnIdentityTaskForEveryModel(t *testing.T) {
	var task MonitoringTask
	for _, tk := range Tasks {
		if tk.Type == TypeCPUCores {
			task = tk
		}
	}
	if task.Type == "" {
		t.Fatalf("no cpu-cores task configured")
	}
	if task.Command != "grep -c '^processor' /proc/cpuinfo" || task.CommandFor != nil {
		t.Errorf("one fixed command for every model expected, got %q / CommandFor set: %v", task.Command, task.CommandFor != nil)
	}
	if task.Refresh != IdentityRefreshInterval || task.Missing == nil {
		t.Fatalf("cpu-cores must be an identity task, got %+v", task)
	}
	if !task.Missing(types.Device{}) {
		t.Errorf("a device without a stored core count is missing it - whether or not its model is linked")
	}
	if task.Missing(types.Device{CPUCores: 4}) {
		t.Errorf("a device with its core count is not missing it")
	}
}

func TestIPAddressesAreNotAStatsType(t *testing.T) {
	if IsValidType(TypeIPAddresses) {
		t.Errorf("expected %q to be excluded from IsValidType", TypeIPAddresses)
	}
}

func TestParseIPAddresses(t *testing.T) {
	out := "2: eth0    inet 192.168.1.5/24 brd 192.168.1.255 scope global eth0\\       valid_lft forever preferred_lft forever\n" +
		"3: br-lan@if5    inet 10.0.0.2/8 scope global br-lan\n" +
		"3: br-lan    inet6 2001:db8::1/64 scope global dynamic \n"
	got, err := Parse(TypeIPAddresses, out)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"addresses":[{"interface":"eth0","address":"192.168.1.5","prefix":24,"family":"ipv4"},` +
		`{"interface":"br-lan","address":"10.0.0.2","prefix":8,"family":"ipv4"},` +
		`{"interface":"br-lan","address":"2001:db8::1","prefix":64,"family":"ipv6"}]}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestParseIPAddressesEmptyOutputMeansNoAddress(t *testing.T) {
	got, err := Parse(TypeIPAddresses, "\n")
	if err != nil || got != `{"addresses":[]}` {
		t.Errorf("got %q, %v", got, err)
	}
}

func TestParseIPAddressesRejectsAnErrorMessage(t *testing.T) {
	if _, err := Parse(TypeIPAddresses, "ip: not found"); err == nil {
		t.Error("an error message must not clear the stored addresses")
	}
}

// wifiInfoBlock builds one "==="-delimited interface block of the shape
// wifiClientsCommand emits (info lines, blank line, then assoclist lines).
func wifiInfoBlock(ssid, mode, channel string, clients ...string) string {
	b := "===\n" +
		"phy0-ap0 ESSID: \"" + ssid + "\"\n" +
		"         Access Point: 2c:c8:1b:ac:3f:c4\n" +
		"         Mode: " + mode + "  Channel: " + channel + "  HT Mode: null\n" +
		"         Center Channel 1: 1 2: unknown\n" +
		"         Tx-Power: 20 dBm  Link Quality: 43/70\n" +
		"         Signal: -67 dBm  Noise: -101 dBm\n" +
		"         Bit Rate: 42.0 MBit/s\n" +
		"         Supports VAPs: yes  PHY name: phy0\n" +
		"\n"
	for _, c := range clients {
		b += c + "\n"
	}
	return b
}

func TestParseWifiClients(t *testing.T) {
	output := wifiInfoBlock("Rath-Home", "Master", "1 (2.412 GHz)",
		"90:70:69:4F:86:50  -69 dBm / -101 dBm (SNR 32)  590 ms ago",
		"80:B5:4E:65:75:58  -57 dBm / -101 dBm (SNR 44)  7770 ms ago",
	) +
		wifiInfoBlock("Guest", "Master", "1 (2.412 GHz)",
			"B6:24:47:C5:93:29  -70 dBm / -101 dBm (SNR 31)  3070 ms ago",
		)

	got, err := Parse(TypeWifiClients, output)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var values map[string]float64
	if err := json.Unmarshal([]byte(got), &values); err != nil {
		t.Fatalf("result is not valid JSON: %v (%s)", err, got)
	}
	if values["count"] != 3 {
		t.Errorf("expected count 3, got %+v", values)
	}
	if values["signal_max"] != -57 {
		t.Errorf("expected best signal -57, got %+v", values)
	}
	if values["signal_min"] != -70 {
		t.Errorf("expected worst signal -70, got %+v", values)
	}
	if diff := values["signal_avg"] - (-65.33); diff > 0.01 || diff < -0.01 {
		t.Errorf("expected average ~-65.33, got %+v", values)
	}
}

func TestParseWifiClientsNoClients(t *testing.T) {
	got, err := Parse(TypeWifiClients, wifiInfoBlock("Rath-Home", "Master", "1 (2.412 GHz)"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != `{"count":0}` {
		t.Errorf("expected {\"count\":0}, got %s", got)
	}
}

func TestParseWifiClientsDetail(t *testing.T) {
	output := wifiInfoBlock("Rath-Home", "Master", "1 (2.412 GHz)",
		"90:70:69:4F:86:50  -69 dBm / -101 dBm (SNR 32)  590 ms ago",
		"80:B5:4E:65:75:58  -57 dBm / -101 dBm (SNR 44)  7770 ms ago",
	) +
		wifiInfoBlock("Guest", "Master", "36 (5.180 GHz)") + // zero clients, 5 GHz
		wifiInfoBlock("Upstream", "Client", "1 (2.412 GHz)",
			"AA:AA:AA:AA:AA:AA  -40 dBm / -95 dBm (SNR 40)  10 ms ago", // a STA's assoclist, must be dropped
		)

	detail, err := ParseWifiClientsDetail(output)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(detail) != 2 {
		t.Fatalf("expected the two Master SSIDs (the Client uplink dropped), got %+v", detail)
	}
	if detail[0].SSID != "Rath-Home" || detail[0].Band != "2g" || len(detail[0].Clients) != 2 {
		t.Errorf("Rath-Home should be 2g with 2 clients, got %+v", detail[0])
	}
	if detail[1].SSID != "Guest" || detail[1].Band != "5g" || len(detail[1].Clients) != 0 {
		t.Errorf("Guest should be 5g with 0 clients (kept, not dropped), got %+v", detail[1])
	}
}

func TestParseInstalledPackages(t *testing.T) {
	got, err := Parse(TypeInstalledPackages, "controller-agent-1.3.6-r1\nbase-files-1573-r17684\nlibc6-dev-2.31-r0\n")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var parsed struct {
		Packages []types.DevicePackage `json:"packages"`
	}
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("not valid JSON: %v", err)
	}
	want := []types.DevicePackage{
		{Name: "controller-agent", Version: "1.3.6-r1"},
		{Name: "base-files", Version: "1573-r17684"},
		{Name: "libc6-dev", Version: "2.31-r0"},
	}
	if len(parsed.Packages) != len(want) {
		t.Fatalf("expected %d packages, got %+v", len(want), parsed.Packages)
	}
	for i := range want {
		if parsed.Packages[i] != want[i] {
			t.Errorf("package %d = %+v, want %+v", i, parsed.Packages[i], want[i])
		}
	}
}

func TestParseInstalledPackagesRejectsGarbageOutput(t *testing.T) {
	// A failing `apk list --installed` prints an error line, not name-version
	// lines - it must error so a bad report never wipes the stored inventory.
	if _, err := Parse(TypeInstalledPackages, "apk: not found\n"); err == nil {
		t.Fatal("expected an error for output with no parseable package line")
	}
	// Empty output (e.g. no packages installed) is not an error.
	if _, err := Parse(TypeInstalledPackages, "\n"); err != nil {
		t.Fatalf("expected no error for empty output, got %v", err)
	}
}
