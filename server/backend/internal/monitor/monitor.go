// Package monitor holds the fixed set of monitoring-tasks the backend schedules
// against every device (Vision.md's "Gathering device-stats") and the parsers for
// their raw output.
//
// No db/mqttservice imports: scheduler and mqttservice.HandleTaskResponse both import
// this package, so it can't import either back (config is a safe leaf).
package monitor

import (
	"time"

	"controller/internal/config"
	"controller/internal/config/openwrt_models"
	"controller/internal/types"
)

// IdentityRefreshInterval re-dispatches the identity tasks (MAC, CPU cores) daily
// once they have a value - those values don't change, this only catches a swapped board.
const IdentityRefreshInterval = 24 * time.Hour

// FirmwareRefreshInterval re-dispatches the hardware-model task hourly once linked -
// it also carries the firmware version, so an upgrade should show within the hour.
const FirmwareRefreshInterval = time.Hour

// DefaultMACAddressFile is read when the linked model doesn't name its own
// (openwrt_models.OpenWRTModel.MACAddressFile).
const DefaultMACAddressFile = "/sys/class/net/eth0/address"

const (
	TypeCPULoad       = "cpu-load"
	TypeRAMUsage      = "ram-usage"
	TypeDiskUsageMain = "diskspace-usage-main"
	TypeDiskUsageTmp  = "diskspace-usage-tmp"
	TypeNetworkLoad   = "network-load"

	// TypeHardwareModel is not a time-series metric - its result links the device to a
	// supported model (mqttservice.recordHardwareModel). An identity task: every tick until
	// the device has a value, then once per FirmwareRefreshInterval.
	TypeHardwareModel = "hardware-model"

	// TypeMACAddress reads the device's MAC from the file its model names (CommandFor).
	// An identity task like TypeHardwareModel; not asked before the model is linked.
	TypeMACAddress = "mac-address"

	// TypeCPUCores counts the device's CPUs (mqttservice.recordCPUCores). An identity task, never a stats row.
	TypeCPUCores = "cpu-cores"

	// TypeIPAddresses lists the device's global-scope addresses (mqttservice.recordIPAddresses),
	// never a stats row. Runs every tick: DHCP leases change and it's what an operator looks up.
	TypeIPAddresses = "ip-addresses"

	// TypeWifiClients counts connected Wi-Fi clients + signal strength (parseWifiClients).
	// Only dispatched to AP devices - wifiClientsCommand returns "" for non-AP models.
	TypeWifiClients = "wifi-clients"

	// TypeInstalledPackages lists the device's installed apk packages
	// (mqttservice.recordInstalledPackages). Never a stats row; recorded into the
	// device_packages table once per GetInstalledPackagesIntervalSeconds.
	TypeInstalledPackages = "installed-packages"

	// TypeAgentMemory is the agent's own memory use, from its heartbeat
	// (mqttservice.recordAgentMemory). A time-series stat but not a monitoring-task -
	// in HeartbeatStatTypes, not Tasks.
	TypeAgentMemory = "agent-memory"
)

// HeartbeatStatTypes are stats metrics sourced from the agent's heartbeat instead of a
// dispatched task - valid for the stats API and rolled up like every Tasks entry.
var HeartbeatStatTypes = []string{TypeAgentMemory}

// wifiClientsCommand lists each Wi-Fi interface's info (ESSID/Mode/Channel) and assoclist -
// the raw shape ParseWifiClientsDetail parses. Empty (skip) for a non-access-point device.
func wifiClientsCommand(d types.Device) string {
	if d.Model == nil {
		return ""
	}
	model, ok := openwrt_models.Lookup(*d.Model)
	if !ok || !model.AP {
		return ""
	}
	return "for iface in $(iwinfo | grep 'ESSID:' | cut -d' ' -f1); do echo \"===\"; iwinfo $iface info; iwinfo $iface assoclist; done"
}

// nonStatTypes are Tasks entries whose result is never a stats-table row - excluded from
// IsValidType so the stats API never claims to query them. Wi-Fi clients live in their own
// tables (types.WifiClient + WifiSSIDStat), so the total is derived from those instead.
var nonStatTypes = map[string]bool{
	TypeHardwareModel:     true,
	TypeMACAddress:        true,
	TypeCPUCores:          true,
	TypeIPAddresses:       true,
	TypeWifiClients:       true,
	TypeInstalledPackages: true,
}

// MonitoringTask is one periodically-scheduled handle_generic_task dispatched to every
// onboarded device. Interval is per-task-type on purpose; today every entry in Tasks shares
// one interval (60s) except wifi-clients (30s, clients roam).
type MonitoringTask struct {
	Type     string
	Command  string
	Interval time.Duration

	// CommandFor, if set, picks the command for one device instead of Command; empty skips.
	CommandFor func(d types.Device) string

	// Refresh > 0 makes this an identity task: every Interval it goes only to devices
	// where Missing reports true, and to every device once per Refresh (and at startup).
	Refresh time.Duration
	Missing func(d types.Device) bool
}

// macAddressCommand reads the MAC address file of d's linked model; empty
// (skip) while no supported model is linked.
func macAddressCommand(d types.Device) string {
	if d.Model == nil {
		return ""
	}
	model, ok := openwrt_models.Lookup(*d.Model)
	if !ok {
		return ""
	}
	file := model.MACAddressFile
	if file == "" {
		file = DefaultMACAddressFile
	}
	return "cat " + file
}

// Tasks is every monitoring-task internal/scheduler dispatches by default, and the set of
// valid `task` values the last-N stats API accepts.
//
// Commands work identically on real hardware and in the e2e test device: "df -P /" rather
// than "df -h /overlay", since /overlay only exists on a real squashfs+overlay boot (on real
// hardware "/" *is* the overlay mount). "-P" guarantees one line per filesystem.
//
// /tmp gets its own entry (TypeDiskUsageTmp): on OpenWRT it's normally its own tmpfs mount,
// so it can fill independently of "/".
var Tasks = buildTasks()

func buildTasks() []MonitoringTask {
	interval := time.Duration(config.GetMonitorIntervalSeconds()) * time.Second
	return []MonitoringTask{
		{Type: TypeCPULoad, Command: "cat /proc/loadavg", Interval: interval},
		{Type: TypeRAMUsage, Command: "cat /proc/meminfo | head -n 5", Interval: interval},
		{Type: TypeDiskUsageMain, Command: "df -P /", Interval: interval},
		{Type: TypeDiskUsageTmp, Command: "df -P /tmp", Interval: interval},
		{Type: TypeNetworkLoad, Command: "cat /proc/net/dev", Interval: interval},
		// One line per address (busybox `ip` knows -o and the scope filter);
		// loopback and link-local addresses are not global scope.
		{Type: TypeIPAddresses, Command: "ip -o addr show scope global", Interval: interval},
		// Wi-Fi clients (count + signal quality); AP models only, sampled
		// faster than the rest (clients roam).
		{Type: TypeWifiClients, CommandFor: wifiClientsCommand, Interval: time.Duration(config.GetMonitorWirelessIntervalSeconds()) * time.Second},
		// Installed apk packages (name-version per line), sampled hourly - the
		// WebUI's package-upgrade list reads from the last recorded inventory.
		{Type: TypeInstalledPackages, Command: "apk list --installed | cut -d ' ' -f1", Interval: time.Duration(config.GetInstalledPackagesIntervalSeconds()) * time.Second},
		{
			Type: TypeHardwareModel, Command: "ubus call system board", Interval: interval,
			Refresh: FirmwareRefreshInterval,
			Missing: func(d types.Device) bool { return d.Model == nil },
		},
		{
			Type: TypeMACAddress, CommandFor: macAddressCommand, Interval: interval,
			Refresh: IdentityRefreshInterval,
			Missing: func(d types.Device) bool { return d.Model != nil && d.MACAddress == "" },
		},
		{
			// One "processor" line per logical CPU - on every OpenWrt target,
			// unlike `nproc` which busybox does not always include.
			Type: TypeCPUCores, Command: "grep -c '^processor' /proc/cpuinfo", Interval: interval,
			Refresh: IdentityRefreshInterval,
			Missing: func(d types.Device) bool { return d.CPUCores == 0 },
		},
	}
}

// StatTypes is every type recorded to the stats table: Tasks' Type values
// (minus nonStatTypes) plus HeartbeatStatTypes.
func StatTypes() []string {
	out := []string{}
	for _, task := range Tasks {
		if !nonStatTypes[task.Type] {
			out = append(out, task.Type)
		}
	}
	return append(out, HeartbeatStatTypes...)
}

// IsValidType reports whether t is one of StatTypes.
func IsValidType(t string) bool {
	for _, st := range StatTypes() {
		if st == t {
			return true
		}
	}
	return false
}
