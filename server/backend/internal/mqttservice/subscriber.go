package mqttservice

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"sync"
	"time"

	"controller/internal/agent"
	"controller/internal/config"
	"controller/internal/config/openwrt_models"
	"controller/internal/db"
	"controller/internal/deviceconfig"
	"controller/internal/monitor"
	"controller/internal/types"
	"controller/internal/util"
)

// taskEventEnvelope covers the fields common to both task_response and
// config_response payloads - just enough to route the event. Result/RC are
// task_response-only (feeds recordMonitoringStat).
type taskEventEnvelope struct {
	ID      string `json:"id"`
	Trigger string `json:"trigger"`
	Event   string `json:"event"`
	Result  string `json:"result"`
	RC      int    `json:"rc"`

	// Error/RollbackSuccess are config_response "end"-only: Error is a pre-start
	// rejection; RollbackSuccess is nil (no rollback) or the agent's verdict,
	// the tri-state HandleConfigResponse maps to finished/failed_rolled_back/failed.
	Error           string `json:"error"`
	RollbackSuccess *bool  `json:"rollback_success"`
}

// HandleHeartbeat processes a message on <connect_id>/tx/heartbeat.
func HandleHeartbeat(store *db.DataStore, topic string, payload []byte) error {
	connectID, err := ConnectIDFromTopic(topic, config.MQTT_TOPIC_TX_HEARTBEAT)
	if err != nil {
		return err
	}

	var hb types.AgentHeartbeat
	if err = json.Unmarshal(payload, &hb); err != nil {
		return fmt.Errorf("mqttservice: invalid heartbeat payload from %s: %w", connectID, err)
	}

	memJSON, err := json.Marshal(hb.Mem)
	if err != nil {
		return err
	}

	if err := store.Device.UpdateDeviceHeartbeat(connectID, hb.Uptime, string(memJSON), time.Now()); err != nil {
		return err
	}

	// Agent package version: recorded separately, on change only, best-effort.
	recordAgentVersion(store, connectID, hb.AgentVersion)

	// Bootstrap package version (`bv`): recorded separately, on change only, best-effort.
	recordBootstrapVersion(store, connectID, hb.BootstrapVersion)

	// Firmware version (`fw`): recorded on change and used to close an
	// upgrade task once the device reconnects on the target version.
	recordFirmwareVersionFromHeartbeat(store, connectID, hb.FirmwareVersion)

	// Uptime (sawtooth) and agent memory stats: best-effort - a failure here
	// must not make the heartbeat look failed, online state is already stored.
	if store.Sawtooth == nil && store.Stat == nil {
		return nil
	}
	d, err := store.Device.GetDeviceByConnectID(connectID)
	if err != nil {
		slog.Error("mqttservice: failed to load device for its heartbeat stats", "connect_id", connectID, "error", err)
		return nil
	}
	recordUptimeSawtooth(store, d.ID, hb.Uptime)
	recordAgentMemory(store, d.ID, hb)
	return nil
}

// recordAgentVersion stores the controller-agent package version, on change only.
func recordAgentVersion(store *db.DataStore, connectID, version string) {
	if version == "" {
		return
	}
	d, err := store.Device.GetDeviceByConnectID(connectID)
	if err != nil {
		slog.Error("mqttservice: failed to load device for its agent version", "connect_id", connectID, "error", err)
		return
	}
	if d.AgentVersion == version {
		return
	}
	if err := store.Device.UpdateDeviceAgentVersion(connectID, version); err != nil {
		slog.Error("mqttservice: failed to store agent version", "connect_id", connectID, "version", version, "error", err)
	}
}

// recordBootstrapVersion stores the controller-agent-bootstrap package version,
// on change only (mirrors recordAgentVersion).
func recordBootstrapVersion(store *db.DataStore, connectID, version string) {
	if version == "" {
		return
	}
	d, err := store.Device.GetDeviceByConnectID(connectID)
	if err != nil {
		slog.Error("mqttservice: failed to load device for its bootstrap version", "connect_id", connectID, "error", err)
		return
	}
	if d.BootstrapVersion == version {
		return
	}
	if err := store.Device.UpdateDeviceBootstrapVersion(connectID, version); err != nil {
		slog.Error("mqttservice: failed to store bootstrap version", "connect_id", connectID, "version", version, "error", err)
	}
}

// recordFirmwareVersionFromHeartbeat stores the reported firmware version (on
// change) and closes an open upgrade task once the device reconnects on the
// target version - the "did it work" verdict, since sysupgrade kills the agent
// before it can report its own end event.
func recordFirmwareVersionFromHeartbeat(store *db.DataStore, connectID, version string) {
	if version == "" {
		return
	}
	d, err := store.Device.GetDeviceByConnectID(connectID)
	if err != nil {
		slog.Error("mqttservice: failed to load device for its firmware version", "connect_id", connectID, "error", err)
		return
	}
	if d.FirmwareVersion != version {
		if err := store.Device.UpdateDeviceFirmwareVersion(d.ID, version); err != nil {
			slog.Error("mqttservice: failed to store firmware version", "device_id", d.ID, "version", version, "error", err)
		}
		// Only a version change proves a reboot (the agent reads `fw` once at
		// startup); a heartbeat still reporting the pre-upgrade version while
		// flashing must not be read as "came back wrong" and marked failed.
		closeUpgradeTaskIfDone(store, d.ID, version)
	}
}

// closeUpgradeTaskIfDone resolves an open system_upgrade task once the firmware
// version is known: finished on target, failed otherwise. No-op unless the task
// is "upgrading".
func closeUpgradeTaskIfDone(store *db.DataStore, deviceID int, firmwareVersion string) {
	task, err := store.Task.GetOpenUpgradeTask(deviceID)
	if errors.Is(err, db.ErrNotFound) {
		return
	}
	if err != nil {
		slog.Error("mqttservice: failed to load open upgrade task", "device_id", deviceID, "error", err)
		return
	}

	var payload types.AgentSystemUpgradePayload
	if err := json.Unmarshal([]byte(task.PayloadJSON), &payload); err != nil {
		slog.Error("mqttservice: failed to parse upgrade task payload", "task_id", task.TaskID, "error", err)
		return
	}
	if payload.TargetVersion == "" {
		return
	}

	status := config.TASK_STATUS_FAILED
	if firmwareVersion == payload.TargetVersion {
		status = config.TASK_STATUS_FINISHED
	}
	if err := store.Task.SetTaskStatus(task.TaskID, status); err != nil {
		slog.Error("mqttservice: failed to close upgrade task", "task_id", task.TaskID, "error", err)
		return
	}
	slog.Info("mqttservice: upgrade task resolved", "task_id", task.TaskID, "device_id", deviceID, "version", firmwareVersion, "status", status)
}

// agentMemoryThrottle is the min time between a device's agent-memory rows.
// A profile/intake state change is written immediately (exact in a chart).
const agentMemoryThrottle = 60 * time.Second

// agentMemoryValue is a monitor.TypeAgentMemory stat's ValueJSON - numbers
// only, so every field is chartable (states as 0/1 series). MemAvailableKB
// is omitted when the heartbeat's mem lacks "available".
type agentMemoryValue struct {
	RssAnonKB      int64  `json:"rss_anon_kb"`
	LuaKB          int64  `json:"lua_kb"`
	MemAvailableKB *int64 `json:"mem_available_kb,omitempty"`
	LowProfile     int    `json:"low_profile"`
	Paused         int    `json:"paused"`
}

// recordAgentMemory stores the agent's self-reported memory use as a
// monitor.TypeAgentMemory stat, throttled to one row per
// agentMemoryThrottle. No-op for agents that don't report it.
func recordAgentMemory(store *db.DataStore, deviceID int, hb types.AgentHeartbeat) {
	if store.Stat == nil || hb.AgentRssAnonKB == nil || hb.AgentLuaKB == nil {
		return
	}
	value := agentMemoryValue{RssAnonKB: *hb.AgentRssAnonKB, LuaKB: *hb.AgentLuaKB}
	if available, ok := hb.Mem["available"].(float64); ok {
		kb := int64(available) / 1024
		value.MemAvailableKB = &kb
	}
	if hb.Profile == "low" {
		value.LowProfile = 1
	}
	if hb.Intake == "paused" {
		value.Paused = 1
	}

	now := time.Now().UTC()
	last, err := store.Stat.GetLastStats(deviceID, monitor.TypeAgentMemory, 1)
	if err != nil {
		slog.Error("mqttservice: failed to load last agent-memory stat", "device_id", deviceID, "error", err)
		return
	}
	if len(last) == 1 && now.Sub(last[0].RecordedAt) < agentMemoryThrottle {
		var prev agentMemoryValue
		if json.Unmarshal([]byte(last[0].ValueJSON), &prev) == nil &&
			prev.LowProfile == value.LowProfile && prev.Paused == value.Paused {
			return
		}
	}

	valueJSON, err := json.Marshal(value)
	if err != nil {
		slog.Error("mqttservice: failed to encode agent-memory stat", "device_id", deviceID, "error", err)
		return
	}
	if err := store.Stat.AddStat(deviceID, monitor.TypeAgentMemory, string(valueJSON), now); err != nil {
		slog.Error("mqttservice: failed to store agent-memory stat", "device_id", deviceID, "error", err)
	}
}

// sawtoothThrottle is the min time between in-place updates of the trailing
// uptime row; a reset (reboot) is always written immediately.
const sawtoothThrottle = 10 * time.Second

// recordUptimeSawtooth stores uptime as a compressed sawtooth (reset
// boundaries plus one trailing "current" row). A drop means reboot (freeze
// peak, append trough); otherwise the current row advances in place, throttled.
func recordUptimeSawtooth(store *db.DataStore, deviceID int, uptime int64) {
	if store.Sawtooth == nil {
		return
	}
	now := time.Now().UTC()
	value := float64(uptime)

	last, err := store.Sawtooth.GetLatest(deviceID, types.SawtoothMetricUptime)
	if errors.Is(err, db.ErrNotFound) {
		if err := store.Sawtooth.Insert(deviceID, types.SawtoothMetricUptime, value, now); err != nil {
			slog.Error("mqttservice: failed to store first uptime sample", "device_id", deviceID, "error", err)
		}
		return
	}
	if err != nil {
		slog.Error("mqttservice: failed to load last uptime sample", "device_id", deviceID, "error", err)
		return
	}

	if value < last.Value {
		// Reboot: the current row freezes as the peak and the new low is its own
		// turning point (else the drop is invisible). Insert trough (frozen) then
		// a fresh "current" row; trough first so List (recorded_at, id ASC) keeps
		// it just before the current row at the same instant.
		if err := store.Sawtooth.Insert(deviceID, types.SawtoothMetricUptime, value, now); err != nil {
			slog.Error("mqttservice: failed to store uptime reset trough", "device_id", deviceID, "error", err)
			return
		}
		if err := store.Sawtooth.Insert(deviceID, types.SawtoothMetricUptime, value, now); err != nil {
			slog.Error("mqttservice: failed to store uptime reset current", "device_id", deviceID, "error", err)
		}
		return
	}

	if now.Sub(last.RecordedAt) < sawtoothThrottle {
		return
	}
	if err := store.Sawtooth.Update(last.ID, value, now); err != nil {
		slog.Error("mqttservice: failed to update current uptime", "device_id", deviceID, "error", err)
	}
}

// HandleTaskResponse processes a message on <connect_id>/tx/task_response.
func HandleTaskResponse(store *db.DataStore, topic string, payload []byte) error {
	if _, err := ConnectIDFromTopic(topic, config.MQTT_TOPIC_TX_TASK_RESPONSE); err != nil {
		return err
	}

	var envelope taskEventEnvelope
	if err := json.Unmarshal(payload, &envelope); err != nil {
		return fmt.Errorf("mqttservice: invalid task_response payload: %w", err)
	}
	if envelope.ID == "" {
		return fmt.Errorf("mqttservice: task_response payload missing 'id'")
	}

	status := config.TASK_STATUS_DISPATCHED
	switch envelope.Trigger {
	case "end":
		if envelope.RC == 0 {
			status = config.TASK_STATUS_FINISHED
		} else {
			status = config.TASK_STATUS_FAILED
		}
	case "start":
		status = config.TASK_STATUS_STARTED
	}

	if err := store.Task.AppendTaskEvent(envelope.ID, string(payload), status); err != nil {
		return err
	}

	if envelope.Trigger == "end" {
		recordMonitoringStat(store, envelope)
		recordApkPin(store, envelope)
	}
	return nil
}

// recordApkPin stores the agent compatibility line a finished apk-pin task
// applied (agent.ExpectedVersion), so internal/apkpin's reconciliation knows
// the device is current and skips re-dispatch. Only rc=0 records.
func recordApkPin(store *db.DataStore, envelope taskEventEnvelope) {
	if envelope.RC != 0 {
		return
	}
	t, err := store.Task.GetTaskByTaskID(envelope.ID)
	if err != nil {
		slog.Error("mqttservice: failed to load task for apk-pin recording", "task_id", envelope.ID, "error", err)
		return
	}
	if t.Kind != config.TASK_KIND_APK_PIN {
		return
	}
	if err := store.Device.UpdateDeviceApkPinVersion(t.DeviceID, agent.ExpectedVersion); err != nil {
		slog.Error("mqttservice: failed to record apk pin version", "device_id", t.DeviceID, "error", err)
	}
}

// recordMonitoringStat stores a finished monitoring-task's output (no-op for
// user-dispatched tasks, which have no MonitorType). Errors are only logged -
// bad output must not look like a failed task_response. TypeHardwareModel isn't
// a stats row (see recordHardwareModel).
func recordMonitoringStat(store *db.DataStore, envelope taskEventEnvelope) {
	if envelope.RC != 0 {
		return
	}

	t, err := store.Task.GetTaskByTaskID(envelope.ID)
	if err != nil {
		slog.Error("mqttservice: failed to load task for stats recording", "task_id", envelope.ID, "error", err)
		return
	}
	if t.MonitorType == "" {
		return
	}

	if t.MonitorType == monitor.TypeHardwareModel {
		recordHardwareModel(store, t.DeviceID, envelope.Result)
		return
	}
	if t.MonitorType == monitor.TypeMACAddress {
		recordMACAddress(store, t.DeviceID, envelope.Result)
		return
	}
	if t.MonitorType == monitor.TypeCPUCores {
		recordCPUCores(store, t.DeviceID, envelope.Result)
		return
	}

	if t.MonitorType == monitor.TypeIPAddresses {
		recordIPAddresses(store, t.DeviceID, envelope.Result)
		return
	}

	if t.MonitorType == monitor.TypeInstalledPackages {
		recordInstalledPackages(store, t.DeviceID, envelope.Result)
		return
	}

	if t.MonitorType == monitor.TypeNetworkLoad {
		recordNetworkLoad(store, t.DeviceID, envelope.Result)
		return
	}

	if t.MonitorType == monitor.TypeWifiClients {
		recordWifiClients(store, t.DeviceID, envelope.Result)
		return
	}

	valueJSON, err := monitor.Parse(t.MonitorType, envelope.Result)
	if err != nil {
		slog.Error("mqttservice: failed to parse monitoring-task output", "task_id", envelope.ID, "monitor_type", t.MonitorType, "error", err)
		return
	}

	if err := store.Stat.AddStat(t.DeviceID, t.MonitorType, valueJSON, time.Now().UTC()); err != nil {
		slog.Error("mqttservice: failed to store stat", "task_id", envelope.ID, "monitor_type", t.MonitorType, "error", err)
	}
}

// networkBaseline is one device's previous summed counters, used to compute the
// next bytes/sec rate. In-memory: raw counters aren't stored, so a restart just
// skips the first sample.
type networkBaseline struct {
	at   time.Time
	sums map[string]int64
}

var networkBaselines = struct {
	sync.Mutex
	m map[int]networkBaseline
}{m: map[int]networkBaseline{}}

// recordNetworkLoad converts a network-load task's /proc/net/dev into a
// bytes/sec gauge. Only the model's physical NICs are summed (VLAN/bridge/Wi-Fi
// would double-count); an unmanaged device records nothing. First sample
// establishes the baseline and is skipped.
func recordNetworkLoad(store *db.DataStore, deviceID int, output string) {
	counters, err := monitor.ParseNetworkCounters(output)
	if err != nil {
		slog.Error("mqttservice: failed to parse network-load output", "device_id", deviceID, "error", err)
		return
	}

	d, err := store.Device.GetDeviceByID(deviceID)
	if err != nil {
		slog.Error("mqttservice: failed to load device for network-load", "device_id", deviceID, "error", err)
		return
	}
	var nics []string
	if d.Model != nil {
		if model, ok := openwrt_models.Lookup(*d.Model); ok {
			nics = model.NICs
		}
	}
	if len(nics) == 0 {
		return // no configured NICs to sum
	}

	sums := monitor.SumNetworkCounters(counters, nics)
	now := time.Now().UTC()

	networkBaselines.Lock()
	prev, ok := networkBaselines.m[deviceID]
	networkBaselines.m[deviceID] = networkBaseline{at: now, sums: sums}
	networkBaselines.Unlock()
	if !ok {
		return // first sample: baseline only
	}

	rate := monitor.NetworkRate(prev.sums, sums, now.Sub(prev.at))
	if len(rate) == 0 {
		return
	}
	valueJSON, err := json.Marshal(rate)
	if err != nil {
		slog.Error("mqttservice: failed to marshal network-load rate", "device_id", deviceID, "error", err)
		return
	}
	if err := store.Stat.AddStat(deviceID, monitor.TypeNetworkLoad, string(valueJSON), now); err != nil {
		slog.Error("mqttservice: failed to store network-load stat", "device_id", deviceID, "error", err)
	}
}

// recordWifiClients parses a wifi-clients task's output into per-SSID×band rows
// (types.WifiClient). MACs are hashed by default. A zero-client SSID is a presence
// row (empty MAC) so "0" stays distinguishable from "never reported".
func recordWifiClients(store *db.DataStore, deviceID int, output string) {
	ssids, err := monitor.ParseWifiClientsDetail(output)
	if err != nil {
		slog.Error("mqttservice: failed to parse wifi-clients output", "device_id", deviceID, "error", err)
		return
	}

	hashMAC := config.GetWifiClientMACHashing()
	now := time.Now().UTC()
	rows := make([]types.WifiClient, 0)
	for _, s := range ssids {
		if len(s.Clients) == 0 {
			rows = append(rows, types.WifiClient{
				DeviceID: deviceID, SSID: s.SSID, Band: s.Band, MAC: "", Signal: 0, RecordedAt: now,
			})
			continue
		}
		for _, c := range s.Clients {
			mac := c.MAC
			if hashMAC {
				mac = util.ShortHashMAC(mac)
			}
			rows = append(rows, types.WifiClient{
				DeviceID:   deviceID,
				SSID:       s.SSID,
				Band:       s.Band,
				MAC:        mac,
				Signal:     c.Signal,
				RecordedAt: now,
			})
		}
	}
	if len(rows) > 0 {
		if err := store.WifiClient.AddWifiClients(rows); err != nil {
			slog.Error("mqttservice: failed to store wifi clients", "device_id", deviceID, "error", err)
		}
	}
}

// recordHardwareModel links deviceID to its reported model, only if supported.
// Unsupported models are logged and ignored - the device stays unmanaged
// (expected, not transient failure).
func recordHardwareModel(store *db.DataStore, deviceID int, output string) {
	valueJSON, err := monitor.Parse(monitor.TypeHardwareModel, output)
	if err != nil {
		slog.Error("mqttservice: failed to parse hardware-model output", "device_id", deviceID, "error", err)
		return
	}

	var parsed struct {
		Model           string `json:"model"`
		FirmwareVersion string `json:"firmware_version"`
	}
	if err := json.Unmarshal([]byte(valueJSON), &parsed); err != nil {
		slog.Error("mqttservice: failed to decode parsed hardware-model output", "device_id", deviceID, "error", err)
		return
	}

	if !openwrt_models.IsSupported(parsed.Model) {
		slog.Warn("mqttservice: device reported an unsupported hardware model - leaving unmanaged", "device_id", deviceID, "model", parsed.Model)
		return
	}

	if err := store.Device.UpdateDeviceModel(deviceID, parsed.Model); err != nil {
		slog.Error("mqttservice: failed to link device to hardware model", "device_id", deviceID, "model", parsed.Model, "error", err)
	}
	if parsed.FirmwareVersion != "" {
		if err := store.Device.UpdateDeviceFirmwareVersion(deviceID, parsed.FirmwareVersion); err != nil {
			slog.Error("mqttservice: failed to store firmware version", "device_id", deviceID, "version", parsed.FirmwareVersion, "error", err)
		}
	}
}

// recordMACAddress stores the reported MAC (never a stats row). A changed value
// is logged (swapped board / copied config) and taken over - the device is truth.
func recordMACAddress(store *db.DataStore, deviceID int, output string) {
	valueJSON, err := monitor.Parse(monitor.TypeMACAddress, output)
	if err != nil {
		slog.Error("mqttservice: failed to parse mac-address output", "device_id", deviceID, "error", err)
		return
	}
	var parsed struct {
		MAC string `json:"mac"`
	}
	if err := json.Unmarshal([]byte(valueJSON), &parsed); err != nil {
		slog.Error("mqttservice: failed to decode parsed mac-address output", "device_id", deviceID, "error", err)
		return
	}

	d, err := store.Device.GetDeviceByID(deviceID)
	if err != nil {
		slog.Error("mqttservice: failed to load device for its MAC address", "device_id", deviceID, "error", err)
		return
	}
	if d.MACAddress == parsed.MAC {
		return
	}
	if d.MACAddress != "" {
		slog.Warn("mqttservice: device reported a different MAC address than the stored one",
			"device_id", deviceID, "stored", d.MACAddress, "reported", parsed.MAC)
	}
	if err := store.Device.UpdateDeviceMACAddress(d.ConnectID, parsed.MAC); err != nil {
		slog.Error("mqttservice: failed to store MAC address", "device_id", deviceID, "error", err)
	}
}

// recordCPUCores stores the reported CPU count (turns load average into a %).
// Never a stats row; a change is logged and taken over.
func recordCPUCores(store *db.DataStore, deviceID int, output string) {
	valueJSON, err := monitor.Parse(monitor.TypeCPUCores, output)
	if err != nil {
		slog.Error("mqttservice: failed to parse cpu-cores output", "device_id", deviceID, "error", err)
		return
	}
	var parsed struct {
		Cores int `json:"cores"`
	}
	if err := json.Unmarshal([]byte(valueJSON), &parsed); err != nil {
		slog.Error("mqttservice: failed to decode parsed cpu-cores output", "device_id", deviceID, "error", err)
		return
	}

	d, err := store.Device.GetDeviceByID(deviceID)
	if err != nil {
		slog.Error("mqttservice: failed to load device for its CPU count", "device_id", deviceID, "error", err)
		return
	}
	if d.CPUCores == parsed.Cores {
		return
	}
	if d.CPUCores != 0 {
		slog.Warn("mqttservice: device reported a different CPU count than the stored one",
			"device_id", deviceID, "stored", d.CPUCores, "reported", parsed.Cores)
	}
	if err := store.Device.UpdateDeviceCPUCores(d.ConnectID, parsed.Cores); err != nil {
		slog.Error("mqttservice: failed to store CPU count", "device_id", deviceID, "error", err)
	}
}

// recordIPAddresses stores the addresses deviceID just reported (never a stats row).
// Unlike identity values it changes with DHCP leases, so it's written only on change.
func recordIPAddresses(store *db.DataStore, deviceID int, output string) {
	valueJSON, err := monitor.Parse(monitor.TypeIPAddresses, output)
	if err != nil {
		slog.Error("mqttservice: failed to parse ip-addresses output", "device_id", deviceID, "error", err)
		return
	}
	var parsed struct {
		Addresses []types.DeviceIP `json:"addresses"`
	}
	if err := json.Unmarshal([]byte(valueJSON), &parsed); err != nil {
		slog.Error("mqttservice: failed to decode parsed ip-addresses output", "device_id", deviceID, "error", err)
		return
	}

	d, err := store.Device.GetDeviceByID(deviceID)
	if err != nil {
		slog.Error("mqttservice: failed to load device for its IP addresses", "device_id", deviceID, "error", err)
		return
	}
	if len(d.IPAddresses) == 0 && len(parsed.Addresses) == 0 || reflect.DeepEqual(d.IPAddresses, parsed.Addresses) {
		return
	}
	if err := store.Device.UpdateDeviceIPAddresses(deviceID, parsed.Addresses); err != nil {
		slog.Error("mqttservice: failed to store IP addresses", "device_id", deviceID, "error", err)
	}
}

// recordInstalledPackages stores the device's installed apk-package inventory
// (never a stats row) - the WebUI's package-upgrade list reads from it.
func recordInstalledPackages(store *db.DataStore, deviceID int, output string) {
	valueJSON, err := monitor.Parse(monitor.TypeInstalledPackages, output)
	if err != nil {
		slog.Error("mqttservice: failed to parse installed-packages output", "device_id", deviceID, "error", err)
		return
	}
	var parsed struct {
		Packages []types.DevicePackage `json:"packages"`
	}
	if err := json.Unmarshal([]byte(valueJSON), &parsed); err != nil {
		slog.Error("mqttservice: failed to decode parsed installed-packages output", "device_id", deviceID, "error", err)
		return
	}
	if err := store.Packages.ReplaceDevicePackages(deviceID, parsed.Packages); err != nil {
		slog.Error("mqttservice: failed to store installed packages", "device_id", deviceID, "error", err)
	}
}

// HandleConfigResponse processes a message on <connect_id>/tx/config_response.
func HandleConfigResponse(store *db.DataStore, topic string, payload []byte) error {
	connectID, err := ConnectIDFromTopic(topic, config.MQTT_TOPIC_TX_CONFIG_RESPONSE)
	if err != nil {
		return err
	}

	var envelope taskEventEnvelope
	if err := json.Unmarshal(payload, &envelope); err != nil {
		return fmt.Errorf("mqttservice: invalid config_response payload: %w", err)
	}
	if envelope.ID == "" {
		return fmt.Errorf("mqttservice: config_response payload missing 'id'")
	}

	status := config.TASK_STATUS_DISPATCHED
	switch envelope.Event {
	case "rcv":
		status = config.TASK_STATUS_RECEIVED
	case "start":
		status = config.TASK_STATUS_STARTED
	case "apply":
		status = config.TASK_STATUS_VERIFYING
	case "end":
		switch {
		case envelope.Error != "":
			// Rejected before any work happened - nothing to roll back.
			status = config.TASK_STATUS_FAILED
		case envelope.RollbackSuccess == nil:
			status = config.TASK_STATUS_FINISHED
		case *envelope.RollbackSuccess:
			status = config.TASK_STATUS_FAILED_ROLLED_BACK
		default:
			status = config.TASK_STATUS_FAILED
		}
	}

	// The agent replays a persisted end event until acked - only the first
	// "finished" counts, or a replay would move the timestamp.
	alreadyFinished := false
	configHash := ""
	if status == config.TASK_STATUS_FINISHED {
		if prev, err := store.Task.GetTaskByTaskID(envelope.ID); err == nil {
			alreadyFinished = prev.Status == config.TASK_STATUS_FINISHED
			// What was applied, for the "config up to date" comparison.
			var sent types.AgentConfigPayload
			if json.Unmarshal([]byte(prev.PayloadJSON), &sent) == nil && len(sent.Files) > 0 {
				configHash = deviceconfig.Hash(sent.Files)
			}
		}
	}

	if err := store.Task.AppendTaskEvent(envelope.ID, string(payload), status); err != nil {
		return err
	}
	if status == config.TASK_STATUS_FINISHED && !alreadyFinished {
		return store.Device.UpdateDeviceLastConfigUpdate(connectID, time.Now(), configHash)
	}
	return nil
}

// HandleUpgradeResponse processes upgrade_response events. The final "apply"
// flips the task to "upgrading"; completion is derived later from the reconnect
// + firmware version (closeUpgradeTaskIfDone), since sysupgrade kills the agent
// before it can confirm.
func HandleUpgradeResponse(store *db.DataStore, topic string, payload []byte) error {
	if _, err := ConnectIDFromTopic(topic, config.MQTT_TOPIC_TX_UPGRADE_RESPONSE); err != nil {
		return err
	}

	var envelope taskEventEnvelope
	if err := json.Unmarshal(payload, &envelope); err != nil {
		return fmt.Errorf("mqttservice: invalid upgrade_response payload: %w", err)
	}
	if envelope.ID == "" {
		return fmt.Errorf("mqttservice: upgrade_response payload missing 'id'")
	}

	status := config.TASK_STATUS_STARTED
	switch envelope.Event {
	case "rcv":
		status = config.TASK_STATUS_RECEIVED
	case "start":
		status = config.TASK_STATUS_STARTED
	case "apply", "end":
		// "apply" is the persisted "going down" event; a replayed "end" is the
		// same (idempotent). An error means the agent refused to flash.
		if envelope.Error != "" {
			status = config.TASK_STATUS_FAILED
		} else {
			status = config.TASK_STATUS_UPGRADING
		}
	default:
		// preflight/download/verify/compat progress events stay "started".
		if envelope.Error != "" {
			status = config.TASK_STATUS_FAILED
		}
	}

	// A replayed "going down" after the task resolved (completion runs on the
	// heartbeat, replay on connect - no order guarantee) must not downgrade it.
	if status == config.TASK_STATUS_UPGRADING {
		if prev, err := store.Task.GetTaskByTaskID(envelope.ID); err == nil && isTerminalTaskStatus(prev.Status) {
			status = prev.Status
		}
	}

	return store.Task.AppendTaskEvent(envelope.ID, string(payload), status)
}

// isTerminalTaskStatus reports whether no further event may move a task out of
// this status.
func isTerminalTaskStatus(status string) bool {
	switch status {
	case config.TASK_STATUS_FINISHED, config.TASK_STATUS_FAILED,
		config.TASK_STATUS_TIMED_OUT, config.TASK_STATUS_FAILED_ROLLED_BACK:
		return true
	}
	return false
}
