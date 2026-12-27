package mqttservice

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/deviceconfig"
	"controller/internal/monitor"
	"controller/internal/types"
)

func TestHandleHeartbeatUpdatesDevice(t *testing.T) {
	var gotConnectID string
	var gotUptime int64
	var gotMemRaw string
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		UpdateDeviceHeartbeatFunc: func(connectID string, uptime int64, memRaw string, at time.Time) error {
			gotConnectID, gotUptime, gotMemRaw = connectID, uptime, memRaw
			return nil
		},
	}}

	payload := []byte(`{"type":"heartbeat","uptime":12345,"mem":{"total":65536,"free":32000}}`)
	err := HandleHeartbeat(store, "openwrt/abc123/tx/heartbeat", payload)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if gotConnectID != "abc123" {
		t.Errorf("expected connect_id 'abc123', got %q", gotConnectID)
	}
	if gotUptime != 12345 {
		t.Errorf("expected uptime 12345, got %d", gotUptime)
	}
	if gotMemRaw == "" || gotMemRaw == "null" {
		t.Errorf("expected mem to be persisted, got %q", gotMemRaw)
	}
}

func TestHandleHeartbeatRecordsFirstUptimeSawtooth(t *testing.T) {
	var gotDeviceID int
	var gotMetric string
	var gotValue float64
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			UpdateDeviceHeartbeatFunc: func(string, int64, string, time.Time) error { return nil },
			GetDeviceByConnectIDFunc:  func(connectID string) (types.Device, error) { return types.Device{ID: 42, ConnectID: connectID}, nil },
		},
		Sawtooth: &db.TestMockSawtoothStore{
			GetLatestFunc: func(int, string) (types.StatSawtooth, error) { return types.StatSawtooth{}, db.ErrNotFound },
			InsertFunc: func(deviceID int, metricType string, value float64, at time.Time) error {
				gotDeviceID, gotMetric, gotValue = deviceID, metricType, value
				return nil
			},
		},
	}
	if err := HandleHeartbeat(store, "openwrt/abc123/tx/heartbeat", []byte(`{"type":"heartbeat","uptime":12345,"mem":{}}`)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotDeviceID != 42 || gotMetric != types.SawtoothMetricUptime || gotValue != 12345 {
		t.Errorf("expected first uptime sample 42/uptime/12345, got %d/%q/%v", gotDeviceID, gotMetric, gotValue)
	}
}

func TestHandleHeartbeatInsertsOnUptimeReset(t *testing.T) {
	inserted := 0
	updated := false
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			UpdateDeviceHeartbeatFunc: func(string, int64, string, time.Time) error { return nil },
			GetDeviceByConnectIDFunc:  func(string) (types.Device, error) { return types.Device{ID: 42}, nil },
		},
		Sawtooth: &db.TestMockSawtoothStore{
			GetLatestFunc: func(int, string) (types.StatSawtooth, error) {
				return types.StatSawtooth{ID: 1, Value: 5000, RecordedAt: time.Now().Add(-time.Minute)}, nil
			},
			InsertFunc: func(int, string, float64, time.Time) error { inserted++; return nil },
			UpdateFunc: func(int, float64, time.Time) error { updated = true; return nil },
		},
	}
	if err := HandleHeartbeat(store, "openwrt/abc123/tx/heartbeat", []byte(`{"type":"heartbeat","uptime":30,"mem":{}}`)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if inserted != 2 || updated {
		t.Errorf("a reset must insert a frozen trough plus a fresh current row, not update: inserted=%d updated=%v", inserted, updated)
	}
}

func TestHandleHeartbeatUpdatesCurrentUptime(t *testing.T) {
	inserted := false
	var updatedID int
	var updatedValue float64
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			UpdateDeviceHeartbeatFunc: func(string, int64, string, time.Time) error { return nil },
			GetDeviceByConnectIDFunc:  func(string) (types.Device, error) { return types.Device{ID: 42}, nil },
		},
		Sawtooth: &db.TestMockSawtoothStore{
			GetLatestFunc: func(int, string) (types.StatSawtooth, error) {
				return types.StatSawtooth{ID: 7, Value: 5000, RecordedAt: time.Now().Add(-time.Minute)}, nil
			},
			InsertFunc: func(int, string, float64, time.Time) error { inserted = true; return nil },
			UpdateFunc: func(id int, value float64, at time.Time) error { updatedID, updatedValue = id, value; return nil },
		},
	}
	if err := HandleHeartbeat(store, "openwrt/abc123/tx/heartbeat", []byte(`{"type":"heartbeat","uptime":5100,"mem":{}}`)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if inserted || updatedID != 7 || updatedValue != 5100 {
		t.Errorf("an increasing value must update the current row: inserted=%v updated=%d/%v", inserted, updatedID, updatedValue)
	}
}

func TestHandleHeartbeatThrottlesCurrentUptimeUpdates(t *testing.T) {
	wrote := false
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			UpdateDeviceHeartbeatFunc: func(string, int64, string, time.Time) error { return nil },
			GetDeviceByConnectIDFunc:  func(string) (types.Device, error) { return types.Device{ID: 42}, nil },
		},
		Sawtooth: &db.TestMockSawtoothStore{
			GetLatestFunc: func(int, string) (types.StatSawtooth, error) {
				return types.StatSawtooth{ID: 7, Value: 5000, RecordedAt: time.Now()}, nil
			},
			InsertFunc: func(int, string, float64, time.Time) error { wrote = true; return nil },
			UpdateFunc: func(int, float64, time.Time) error { wrote = true; return nil },
		},
	}
	if err := HandleHeartbeat(store, "openwrt/abc123/tx/heartbeat", []byte(`{"type":"heartbeat","uptime":5005,"mem":{}}`)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if wrote {
		t.Errorf("a current-value update within the throttle window must be skipped")
	}
}

// agentMemoryStore wires a heartbeat store whose last agent-memory row is last
// (nil: none) and records every AddStat into added.
func agentMemoryStore(last *types.Stat, added *[]types.Stat) *db.DataStore {
	return &db.DataStore{
		Device: &db.TestMockDeviceStore{
			UpdateDeviceHeartbeatFunc: func(string, int64, string, time.Time) error { return nil },
			GetDeviceByConnectIDFunc:  func(string) (types.Device, error) { return types.Device{ID: 42}, nil },
		},
		Stat: &db.TestMockStatStore{
			GetLastStatsFunc: func(deviceID int, monitorType string, limit int) ([]types.Stat, error) {
				if last == nil {
					return []types.Stat{}, nil
				}
				return []types.Stat{*last}, nil
			},
			AddStatFunc: func(deviceID int, monitorType, valueJSON string, at time.Time) error {
				*added = append(*added, types.Stat{DeviceID: deviceID, MonitorType: monitorType, ValueJSON: valueJSON, RecordedAt: at})
				return nil
			},
		},
	}
}

func TestHandleHeartbeatRecordsAgentMemory(t *testing.T) {
	var added []types.Stat
	store := agentMemoryStore(nil, &added)
	payload := []byte(`{"type":"heartbeat","uptime":100,"mem":{"available":10485760},"mem_rss_anon_kb":2048,"mem_lua_kb":512}`)
	if err := HandleHeartbeat(store, "openwrt/abc123/tx/heartbeat", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(added) != 1 {
		t.Fatalf("expected one agent-memory stat, got %d", len(added))
	}
	want := `{"rss_anon_kb":2048,"lua_kb":512,"mem_available_kb":10240,"low_profile":0,"paused":0}`
	if added[0].DeviceID != 42 || added[0].MonitorType != monitor.TypeAgentMemory || added[0].ValueJSON != want {
		t.Errorf("unexpected stat: %+v", added[0])
	}
}

func TestHandleHeartbeatSkipsAgentMemoryFromOldAgents(t *testing.T) {
	var added []types.Stat
	store := agentMemoryStore(nil, &added)
	if err := HandleHeartbeat(store, "openwrt/abc123/tx/heartbeat", []byte(`{"type":"heartbeat","uptime":100,"mem":{}}`)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(added) != 0 {
		t.Errorf("a heartbeat without agent memory fields must not write a stat, got %+v", added)
	}
}

func TestHandleHeartbeatThrottlesAgentMemory(t *testing.T) {
	var added []types.Stat
	last := types.Stat{ValueJSON: `{"rss_anon_kb":2000,"lua_kb":500,"low_profile":0,"paused":0}`, RecordedAt: time.Now().Add(-10 * time.Second)}
	store := agentMemoryStore(&last, &added)
	payload := []byte(`{"type":"heartbeat","uptime":100,"mem":{},"mem_rss_anon_kb":2048,"mem_lua_kb":512}`)
	if err := HandleHeartbeat(store, "openwrt/abc123/tx/heartbeat", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(added) != 0 {
		t.Errorf("a row within the throttle window must be skipped, got %+v", added)
	}

	last.RecordedAt = time.Now().Add(-61 * time.Second)
	if err := HandleHeartbeat(store, "openwrt/abc123/tx/heartbeat", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(added) != 1 {
		t.Errorf("a row after the throttle window must be written, got %d", len(added))
	}
}

func TestHandleHeartbeatWritesAgentMemoryStateChangeImmediately(t *testing.T) {
	var added []types.Stat
	last := types.Stat{ValueJSON: `{"rss_anon_kb":2000,"lua_kb":500,"low_profile":0,"paused":0}`, RecordedAt: time.Now()}
	store := agentMemoryStore(&last, &added)
	payload := []byte(`{"type":"heartbeat","uptime":100,"mem":{},"mem_rss_anon_kb":2048,"mem_lua_kb":512,"profile":"low","intake":"paused"}`)
	if err := HandleHeartbeat(store, "openwrt/abc123/tx/heartbeat", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := `{"rss_anon_kb":2048,"lua_kb":512,"low_profile":1,"paused":1}`
	if len(added) != 1 || added[0].ValueJSON != want {
		t.Errorf("a state change must be written despite the throttle, got %+v", added)
	}
}

func TestHandleHeartbeatRejectsMalformedTopic(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{}}
	if err := HandleHeartbeat(store, "not-an-openwrt-topic", []byte(`{}`)); err != ErrUnrecognizedTopic {
		t.Fatalf("expected ErrUnrecognizedTopic, got %v", err)
	}
}

// versionStore wires a heartbeat store whose device carries agentVersion and
// records UpdateDeviceAgentVersion into gotConnectID/gotVersion.
func versionStore(agentVersion string, gotConnectID, gotVersion *string) *db.DataStore {
	return &db.DataStore{
		Device: &db.TestMockDeviceStore{
			UpdateDeviceHeartbeatFunc: func(string, int64, string, time.Time) error { return nil },
			GetDeviceByConnectIDFunc: func(connectID string) (types.Device, error) {
				return types.Device{ID: 42, ConnectID: connectID, AgentVersion: agentVersion}, nil
			},
			UpdateDeviceAgentVersionFunc: func(connectID, version string) error {
				*gotConnectID, *gotVersion = connectID, version
				return nil
			},
		},
	}
}

func TestHandleHeartbeatStoresAgentVersion(t *testing.T) {
	var gotConnectID, gotVersion string
	store := versionStore("", &gotConnectID, &gotVersion)
	payload := []byte(`{"type":"heartbeat","uptime":100,"mem":{},"v":"1.1.0"}`)
	if err := HandleHeartbeat(store, "openwrt/abc123/tx/heartbeat", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotConnectID != "abc123" || gotVersion != "1.1.0" {
		t.Errorf("expected the reported version to be stored, got %q/%q", gotConnectID, gotVersion)
	}
}

func TestHandleHeartbeatLeavesAnUnchangedAgentVersionAlone(t *testing.T) {
	var gotConnectID, gotVersion string
	store := versionStore("1.1.0", &gotConnectID, &gotVersion)
	if err := HandleHeartbeat(store, "openwrt/abc123/tx/heartbeat", []byte(`{"type":"heartbeat","uptime":100,"mem":{},"v":"1.1.0"}`)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotConnectID != "" || gotVersion != "" {
		t.Errorf("an unchanged version must not be written again, got %q/%q", gotConnectID, gotVersion)
	}
}

func TestHandleHeartbeatTakesOverAChangedAgentVersion(t *testing.T) {
	var gotConnectID, gotVersion string
	store := versionStore("1.0.0", &gotConnectID, &gotVersion)
	if err := HandleHeartbeat(store, "openwrt/abc123/tx/heartbeat", []byte(`{"type":"heartbeat","uptime":100,"mem":{},"v":"1.1.0"}`)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotConnectID != "abc123" || gotVersion != "1.1.0" {
		t.Errorf("a changed version must be taken over, got %q/%q", gotConnectID, gotVersion)
	}
}

func TestHandleHeartbeatSkipsAgentVersionFromOldAgents(t *testing.T) {
	var gotConnectID, gotVersion string
	store := versionStore("", &gotConnectID, &gotVersion)
	if err := HandleHeartbeat(store, "openwrt/abc123/tx/heartbeat", []byte(`{"type":"heartbeat","uptime":100,"mem":{}}`)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotConnectID != "" || gotVersion != "" {
		t.Errorf("a heartbeat without a version must not write one, got %q/%q", gotConnectID, gotVersion)
	}
}

func TestRecordBootstrapVersionStoresOnChange(t *testing.T) {
	var gotConnectID, gotVersion string
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		GetDeviceByConnectIDFunc: func(connectID string) (types.Device, error) {
			return types.Device{ConnectID: connectID, BootstrapVersion: "1.0.0"}, nil
		},
		UpdateDeviceBootstrapVersionFunc: func(connectID, version string) error {
			gotConnectID, gotVersion = connectID, version
			return nil
		},
	}}
	recordBootstrapVersion(store, "abc123", "1.0.1")
	if gotConnectID != "abc123" || gotVersion != "1.0.1" {
		t.Errorf("expected the changed version to be stored, got %q/%q", gotConnectID, gotVersion)
	}
}

func TestRecordBootstrapVersionSkipsEmptyAndUnchanged(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		GetDeviceByConnectIDFunc: func(connectID string) (types.Device, error) {
			return types.Device{ConnectID: connectID, BootstrapVersion: "1.0.0"}, nil
		},
		UpdateDeviceBootstrapVersionFunc: func(connectID, version string) error {
			t.Errorf("must not write version %q", version)
			return nil
		},
	}}
	recordBootstrapVersion(store, "abc123", "")    // empty -> skip
	recordBootstrapVersion(store, "abc123", "1.0.0") // unchanged -> skip
}

func TestRecordInstalledPackagesStoresInventory(t *testing.T) {
	var gotDeviceID int
	var got []types.DevicePackage
	store := &db.DataStore{Packages: &db.TestMockDevicePackageStore{
		ReplaceDevicePackagesFunc: func(deviceID int, pkgs []types.DevicePackage) error {
			gotDeviceID = deviceID
			got = pkgs
			return nil
		},
	}}
	recordInstalledPackages(store, 42, "controller-agent-1.3.6-r1\nbase-files-1573-r0\n")
	if gotDeviceID != 42 {
		t.Errorf("expected device id 42, got %d", gotDeviceID)
	}
	if len(got) != 2 || got[0].Name != "controller-agent" || got[1].Name != "base-files" {
		t.Errorf("expected the parsed packages, got %+v", got)
	}
}

func TestRecordInstalledPackagesSkipsGarbage(t *testing.T) {
	called := false
	store := &db.DataStore{Packages: &db.TestMockDevicePackageStore{
		ReplaceDevicePackagesFunc: func(int, []types.DevicePackage) error { called = true; return nil },
	}}
	recordInstalledPackages(store, 42, "apk: not found\n")
	if called {
		t.Error("garbage output must not overwrite the stored inventory")
	}
}

func TestHandleHeartbeatRejectsMalformedPayload(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{}}
	if err := HandleHeartbeat(store, "openwrt/abc123/tx/heartbeat", []byte(`not-json`)); err == nil {
		t.Fatalf("expected error for malformed payload")
	}
}

func TestHandleTaskResponseEndMarksFinished(t *testing.T) {
	var gotTaskID, gotStatus string
	store := &db.DataStore{Task: &db.TestMockTaskStore{
		AppendTaskEventFunc: func(taskID, eventJSON, status string) error {
			gotTaskID, gotStatus = taskID, status
			return nil
		},
	}}

	payload := []byte(`{"id":"task-1","trigger":"end","result":"ok","rc":0}`)
	if err := HandleTaskResponse(store, "openwrt/abc123/tx/task_response", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotTaskID != "task-1" {
		t.Errorf("expected task_id 'task-1', got %q", gotTaskID)
	}
	if gotStatus != config.TASK_STATUS_FINISHED {
		t.Errorf("expected status %q, got %q", config.TASK_STATUS_FINISHED, gotStatus)
	}
}

func TestHandleTaskResponseEndMarksFailedOnNonZeroRC(t *testing.T) {
	var gotStatus string
	store := &db.DataStore{Task: &db.TestMockTaskStore{
		AppendTaskEventFunc: func(taskID, eventJSON, status string) error {
			gotStatus = status
			return nil
		},
	}}

	payload := []byte(`{"id":"task-1","trigger":"end","result":"","rc":1}`)
	if err := HandleTaskResponse(store, "openwrt/abc123/tx/task_response", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotStatus != config.TASK_STATUS_FAILED {
		t.Errorf("expected status %q, got %q", config.TASK_STATUS_FAILED, gotStatus)
	}
}

func TestHandleTaskResponseStartMarksStarted(t *testing.T) {
	var gotStatus string
	store := &db.DataStore{Task: &db.TestMockTaskStore{
		AppendTaskEventFunc: func(taskID, eventJSON, status string) error {
			gotStatus = status
			return nil
		},
	}}

	payload := []byte(`{"id":"task-1","trigger":"start","result":"","rc":0}`)
	if err := HandleTaskResponse(store, "openwrt/abc123/tx/task_response", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotStatus != config.TASK_STATUS_STARTED {
		t.Errorf("expected status %q, got %q", config.TASK_STATUS_STARTED, gotStatus)
	}
}

func TestHandleTaskResponseRecordsStatForMonitoringTask(t *testing.T) {
	var gotDeviceID int
	var gotMonitorType, gotValueJSON string
	store := &db.DataStore{
		Task: &db.TestMockTaskStore{
			AppendTaskEventFunc: func(taskID, eventJSON, status string) error { return nil },
			GetTaskByTaskIDFunc: func(taskID string) (types.Task, error) {
				return types.Task{TaskID: taskID, DeviceID: 42, MonitorType: monitor.TypeCPULoad}, nil
			},
		},
		Stat: &db.TestMockStatStore{
			AddStatFunc: func(deviceID int, monitorType, valueJSON string, recordedAt time.Time) error {
				gotDeviceID, gotMonitorType, gotValueJSON = deviceID, monitorType, valueJSON
				return nil
			},
		},
	}

	payload := []byte(`{"id":"task-1","trigger":"end","result":"0.15 0.10 0.05 1/1 1","rc":0}`)
	if err := HandleTaskResponse(store, "openwrt/abc123/tx/task_response", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if gotDeviceID != 42 {
		t.Errorf("expected device_id 42, got %d", gotDeviceID)
	}
	if gotMonitorType != monitor.TypeCPULoad {
		t.Errorf("expected monitor_type %q, got %q", monitor.TypeCPULoad, gotMonitorType)
	}
	if gotValueJSON == "" {
		t.Errorf("expected a parsed value to be stored")
	}
}

func resetNetworkBaselines() {
	networkBaselines.Lock()
	networkBaselines.m = map[int]networkBaseline{}
	networkBaselines.Unlock()
}

func networkLoadStore(model *string, onStat func(monitorType, valueJSON string)) *db.DataStore {
	return &db.DataStore{
		Task: &db.TestMockTaskStore{
			AppendTaskEventFunc: func(string, string, string) error { return nil },
			GetTaskByTaskIDFunc: func(string) (types.Task, error) {
				return types.Task{TaskID: "task-1", DeviceID: 42, MonitorType: monitor.TypeNetworkLoad}, nil
			},
		},
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(int) (types.Device, error) { return types.Device{ID: 42, Model: model}, nil },
		},
		Stat: &db.TestMockStatStore{
			AddStatFunc: func(deviceID int, monitorType, valueJSON string, recordedAt time.Time) error {
				onStat(monitorType, valueJSON)
				return nil
			},
		},
	}
}

func TestHandleTaskResponseRecordsNetworkLoadGauge(t *testing.T) {
	resetNetworkBaselines()
	networkBaselines.Lock()
	networkBaselines.m[42] = networkBaseline{
		at:   time.Now().Add(-60 * time.Second),
		sums: map[string]int64{"rx_bytes": 0, "tx_bytes": 0},
	}
	networkBaselines.Unlock()

	model := "OWRT-Controller Test AP (default, 1 NIC)"
	var gotMonitorType, gotValueJSON string
	store := networkLoadStore(&model, func(mt, v string) { gotMonitorType, gotValueJSON = mt, v })

	output := " lo: 1 1 0 0 0 0 0 0 1 1 0 0 0 0 0 0\n" +
		" eth0: 6000 10 0 0 0 0 0 0 3000 5 0 0 0 0 0 0\n"
	payload, _ := json.Marshal(map[string]any{"id": "task-1", "trigger": "end", "result": output, "rc": 0})
	if err := HandleTaskResponse(store, "openwrt/abc123/tx/task_response", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if gotMonitorType != monitor.TypeNetworkLoad {
		t.Fatalf("expected network-load to be stored, got %q", gotMonitorType)
	}
	var v map[string]float64
	if err := json.Unmarshal([]byte(gotValueJSON), &v); err != nil {
		t.Fatalf("stored value is not JSON: %v (%s)", err, gotValueJSON)
	}
	// 6000/3000 bytes over ~60s: ~100/50 B/s, but elapsed time is measured at
	// ingest, so check a range rather than an exact value.
	if v["rx_bytes_per_sec"] < 90 || v["rx_bytes_per_sec"] > 110 {
		t.Errorf("expected rx ~100 B/s, got %v", v["rx_bytes_per_sec"])
	}
	if v["tx_bytes_per_sec"] < 45 || v["tx_bytes_per_sec"] > 55 {
		t.Errorf("expected tx ~50 B/s, got %v", v["tx_bytes_per_sec"])
	}
}

func TestHandleTaskResponseSkipsFirstNetworkLoadSample(t *testing.T) {
	resetNetworkBaselines()
	model := "OWRT-Controller Test AP (default, 1 NIC)"
	statCalled := false
	store := networkLoadStore(&model, func(_, _ string) { statCalled = true })

	output := " lo: 1 1 0 0 0 0 0 0 1 1 0 0 0 0 0 0\n" +
		" eth0: 6000 10 0 0 0 0 0 0 3000 5 0 0 0 0 0 0\n"
	payload, _ := json.Marshal(map[string]any{"id": "task-1", "trigger": "end", "result": output, "rc": 0})
	if err := HandleTaskResponse(store, "openwrt/abc123/tx/task_response", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if statCalled {
		t.Errorf("the first network-load sample must only establish a baseline, not store a stat")
	}
}

func TestHandleTaskResponseSkipsNetworkLoadForUnmanagedDevice(t *testing.T) {
	resetNetworkBaselines()
	networkBaselines.Lock()
	networkBaselines.m[42] = networkBaseline{
		at:   time.Now().Add(-60 * time.Second),
		sums: map[string]int64{"rx_bytes": 0, "tx_bytes": 0},
	}
	networkBaselines.Unlock()

	statCalled := false
	store := networkLoadStore(nil, func(_, _ string) { statCalled = true })

	output := " lo: 1 1 0 0 0 0 0 0 1 1 0 0 0 0 0 0\n" +
		" eth0: 6000 10 0 0 0 0 0 0 3000 5 0 0 0 0 0 0\n"
	payload, _ := json.Marshal(map[string]any{"id": "task-1", "trigger": "end", "result": output, "rc": 0})
	if err := HandleTaskResponse(store, "openwrt/abc123/tx/task_response", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if statCalled {
		t.Errorf("an unmanaged device has no configured NICs and must not record network-load")
	}
}

func TestHandleTaskResponseSkipsStatForNonMonitoringTask(t *testing.T) {
	statCalled := false
	store := &db.DataStore{
		Task: &db.TestMockTaskStore{
			AppendTaskEventFunc: func(taskID, eventJSON, status string) error { return nil },
			GetTaskByTaskIDFunc: func(taskID string) (types.Task, error) {
				return types.Task{TaskID: taskID, DeviceID: 42}, nil // no MonitorType
			},
		},
		Stat: &db.TestMockStatStore{
			AddStatFunc: func(deviceID int, monitorType, valueJSON string, recordedAt time.Time) error {
				statCalled = true
				return nil
			},
		},
	}

	payload := []byte(`{"id":"task-1","trigger":"end","result":"hello","rc":0}`)
	if err := HandleTaskResponse(store, "openwrt/abc123/tx/task_response", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if statCalled {
		t.Errorf("expected no stat to be recorded for a non-monitoring task")
	}
}

func TestHandleTaskResponseSkipsStatOnNonZeroRC(t *testing.T) {
	statCalled := false
	store := &db.DataStore{
		Task: &db.TestMockTaskStore{
			AppendTaskEventFunc: func(taskID, eventJSON, status string) error { return nil },
			GetTaskByTaskIDFunc: func(taskID string) (types.Task, error) {
				return types.Task{TaskID: taskID, DeviceID: 42, MonitorType: monitor.TypeCPULoad}, nil
			},
		},
		Stat: &db.TestMockStatStore{
			AddStatFunc: func(deviceID int, monitorType, valueJSON string, recordedAt time.Time) error {
				statCalled = true
				return nil
			},
		},
	}

	payload := []byte(`{"id":"task-1","trigger":"end","result":"","rc":1}`)
	if err := HandleTaskResponse(store, "openwrt/abc123/tx/task_response", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if statCalled {
		t.Errorf("expected no stat to be recorded when the command failed (rc != 0)")
	}
}

func TestHandleTaskResponseLinksSupportedHardwareModel(t *testing.T) {
	var gotDeviceID int
	var gotModel string
	store := &db.DataStore{
		Task: &db.TestMockTaskStore{
			AppendTaskEventFunc: func(taskID, eventJSON, status string) error { return nil },
			GetTaskByTaskIDFunc: func(taskID string) (types.Task, error) {
				return types.Task{TaskID: taskID, DeviceID: 42, MonitorType: monitor.TypeHardwareModel}, nil
			},
		},
		Device: &db.TestMockDeviceStore{
			UpdateDeviceModelFunc: func(deviceID int, model string) error {
				gotDeviceID, gotModel = deviceID, model
				return nil
			},
		},
	}

	payload := []byte(`{"id":"task-1","trigger":"end","result":"{\"model\":\"OWRT-Controller Test AP (DSA, 1 NIC)\"}","rc":0}`)
	if err := HandleTaskResponse(store, "openwrt/abc123/tx/task_response", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if gotDeviceID != 42 {
		t.Errorf("expected device_id 42, got %d", gotDeviceID)
	}
	if gotModel != "OWRT-Controller Test AP (DSA, 1 NIC)" {
		t.Errorf("expected model %q, got %q", "OWRT-Controller Test AP (DSA, 1 NIC)", gotModel)
	}
}

func TestHandleTaskResponseSkipsLinkingForUnsupportedHardwareModel(t *testing.T) {
	linkCalled := false
	store := &db.DataStore{
		Task: &db.TestMockTaskStore{
			AppendTaskEventFunc: func(taskID, eventJSON, status string) error { return nil },
			GetTaskByTaskIDFunc: func(taskID string) (types.Task, error) {
				return types.Task{TaskID: taskID, DeviceID: 42, MonitorType: monitor.TypeHardwareModel}, nil
			},
		},
		Device: &db.TestMockDeviceStore{
			UpdateDeviceModelFunc: func(deviceID int, model string) error {
				linkCalled = true
				return nil
			},
		},
	}

	payload := []byte(`{"id":"task-1","trigger":"end","result":"{\"model\":\"Some Unsupported Router\"}","rc":0}`)
	if err := HandleTaskResponse(store, "openwrt/abc123/tx/task_response", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if linkCalled {
		t.Errorf("expected the device to stay unlinked for an unsupported model")
	}
}

func TestHandleTaskResponseDoesNotRecordStatForHardwareModel(t *testing.T) {
	statCalled := false
	store := &db.DataStore{
		Task: &db.TestMockTaskStore{
			AppendTaskEventFunc: func(taskID, eventJSON, status string) error { return nil },
			GetTaskByTaskIDFunc: func(taskID string) (types.Task, error) {
				return types.Task{TaskID: taskID, DeviceID: 42, MonitorType: monitor.TypeHardwareModel}, nil
			},
		},
		Device: &db.TestMockDeviceStore{},
		Stat: &db.TestMockStatStore{
			AddStatFunc: func(deviceID int, monitorType, valueJSON string, recordedAt time.Time) error {
				statCalled = true
				return nil
			},
		},
	}

	payload := []byte(`{"id":"task-1","trigger":"end","result":"{\"model\":\"OWRT-Controller Test AP (DSA, 1 NIC)\"}","rc":0}`)
	if err := HandleTaskResponse(store, "openwrt/abc123/tx/task_response", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if statCalled {
		t.Errorf("expected hardware-model to never be recorded as a stat")
	}
}

func TestHandleTaskResponseRejectsMissingID(t *testing.T) {
	store := &db.DataStore{Task: &db.TestMockTaskStore{}}
	payload := []byte(`{"trigger":"end"}`)
	if err := HandleTaskResponse(store, "openwrt/abc123/tx/task_response", payload); err == nil {
		t.Fatalf("expected error for missing id")
	}
}

func TestHandleConfigResponseStartMarksStarted(t *testing.T) {
	var gotStatus string
	store := &db.DataStore{Task: &db.TestMockTaskStore{
		AppendTaskEventFunc: func(taskID, eventJSON, status string) error {
			gotStatus = status
			return nil
		},
	}}

	payload := []byte(`{"id":"cfg-1","event":"start"}`)
	if err := HandleConfigResponse(store, "openwrt/abc123/tx/config_response", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotStatus != config.TASK_STATUS_STARTED {
		t.Errorf("expected status %q, got %q", config.TASK_STATUS_STARTED, gotStatus)
	}
}

func TestHandleConfigResponseApplyMarksVerifying(t *testing.T) {
	var gotStatus string
	store := &db.DataStore{Task: &db.TestMockTaskStore{
		AppendTaskEventFunc: func(taskID, eventJSON, status string) error {
			gotStatus = status
			return nil
		},
	}}

	payload := []byte(`{"id":"cfg-1","event":"apply"}`)
	if err := HandleConfigResponse(store, "openwrt/abc123/tx/config_response", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotStatus != config.TASK_STATUS_VERIFYING {
		t.Errorf("expected status %q, got %q", config.TASK_STATUS_VERIFYING, gotStatus)
	}
}

func TestHandleConfigResponseEndMarksFinished(t *testing.T) {
	var gotStatus, gotConnectID, gotHash string
	var gotAt time.Time
	sentFiles := map[string]string{"/etc/config/system": "config system\n"}
	store := &db.DataStore{
		Task: &db.TestMockTaskStore{
			GetTaskByTaskIDFunc: func(taskID string) (types.Task, error) {
				payload, _ := json.Marshal(types.AgentConfigPayload{ID: taskID, Files: sentFiles})
				return types.Task{TaskID: taskID, Status: config.TASK_STATUS_DISPATCHED, PayloadJSON: string(payload)}, nil
			},
			AppendTaskEventFunc: func(taskID, eventJSON, status string) error {
				gotStatus = status
				return nil
			},
		},
		Device: &db.TestMockDeviceStore{
			UpdateDeviceLastConfigUpdateFunc: func(connectID string, at time.Time, configHash string) error {
				gotConnectID, gotAt, gotHash = connectID, at, configHash
				return nil
			},
		},
	}

	payload := []byte(`{"id":"cfg-1","event":"end"}`)
	if err := HandleConfigResponse(store, "openwrt/abc123/tx/config_response", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotStatus != config.TASK_STATUS_FINISHED {
		t.Errorf("expected status %q, got %q", config.TASK_STATUS_FINISHED, gotStatus)
	}
	if gotConnectID != "abc123" || time.Since(gotAt) > time.Minute {
		t.Errorf("expected the device's last config update to be stamped now, got %q at %v", gotConnectID, gotAt)
	}
	if gotHash != deviceconfig.Hash(sentFiles) {
		t.Errorf("expected the hash of the files that were sent, got %q", gotHash)
	}
}

func TestHandleConfigResponseReplayedFinishedDoesNotMoveTimestamp(t *testing.T) {
	stamped := false
	store := &db.DataStore{
		Task: &db.TestMockTaskStore{
			GetTaskByTaskIDFunc: func(taskID string) (types.Task, error) {
				return types.Task{TaskID: taskID, Status: config.TASK_STATUS_FINISHED}, nil
			},
			AppendTaskEventFunc: func(taskID, eventJSON, status string) error { return nil },
		},
		Device: &db.TestMockDeviceStore{
			UpdateDeviceLastConfigUpdateFunc: func(string, time.Time, string) error {
				stamped = true
				return nil
			},
		},
	}
	if err := HandleConfigResponse(store, "openwrt/abc123/tx/config_response", []byte(`{"id":"cfg-1","event":"end"}`)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if stamped {
		t.Errorf("a replayed end event of an already finished update must not move the timestamp")
	}
}

func TestHandleConfigResponseUnsuccessfulEndsDoNotStamp(t *testing.T) {
	for name, payload := range map[string]string{
		"rolled back":      `{"id":"cfg-1","event":"end","rollback_success":true}`,
		"rollback failed":  `{"id":"cfg-1","event":"end","rollback_success":false}`,
		"rejected (error)": `{"id":"cfg-1","event":"end","error":"Update locked"}`,
		"start":            `{"id":"cfg-1","event":"start"}`,
		"apply":            `{"id":"cfg-1","event":"apply"}`,
	} {
		t.Run(name, func(t *testing.T) {
			stamped := false
			store := &db.DataStore{
				Task: &db.TestMockTaskStore{AppendTaskEventFunc: func(string, string, string) error { return nil }},
				Device: &db.TestMockDeviceStore{
					UpdateDeviceLastConfigUpdateFunc: func(string, time.Time, string) error {
						stamped = true
						return nil
					},
				},
			}
			if err := HandleConfigResponse(store, "openwrt/abc123/tx/config_response", []byte(payload)); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if stamped {
				t.Errorf("only a successful update may stamp the device")
			}
		})
	}
}

func TestHandleConfigResponseEndMarksFailedRolledBack(t *testing.T) {
	var gotStatus string
	store := &db.DataStore{Task: &db.TestMockTaskStore{
		AppendTaskEventFunc: func(taskID, eventJSON, status string) error {
			gotStatus = status
			return nil
		},
	}}

	payload := []byte(`{"id":"cfg-1","event":"end","rollback_success":true}`)
	if err := HandleConfigResponse(store, "openwrt/abc123/tx/config_response", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotStatus != config.TASK_STATUS_FAILED_ROLLED_BACK {
		t.Errorf("expected status %q, got %q", config.TASK_STATUS_FAILED_ROLLED_BACK, gotStatus)
	}
}

func TestHandleConfigResponseEndMarksFailedWhenRollbackFails(t *testing.T) {
	var gotStatus string
	store := &db.DataStore{Task: &db.TestMockTaskStore{
		AppendTaskEventFunc: func(taskID, eventJSON, status string) error {
			gotStatus = status
			return nil
		},
	}}

	payload := []byte(`{"id":"cfg-1","event":"end","rollback_success":false}`)
	if err := HandleConfigResponse(store, "openwrt/abc123/tx/config_response", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotStatus != config.TASK_STATUS_FAILED {
		t.Errorf("expected status %q, got %q", config.TASK_STATUS_FAILED, gotStatus)
	}
}

func TestHandleConfigResponseEndMarksFailedOnRejectionError(t *testing.T) {
	var gotStatus string
	store := &db.DataStore{Task: &db.TestMockTaskStore{
		AppendTaskEventFunc: func(taskID, eventJSON, status string) error {
			gotStatus = status
			return nil
		},
	}}

	payload := []byte(`{"id":"cfg-1","event":"end","error":"Update locked: Another configuration update is in progress"}`)
	if err := HandleConfigResponse(store, "openwrt/abc123/tx/config_response", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotStatus != config.TASK_STATUS_FAILED {
		t.Errorf("expected status %q, got %q", config.TASK_STATUS_FAILED, gotStatus)
	}
}

func macStore(stored string, gotMAC *string, statCalled *bool) *db.DataStore {
	return &db.DataStore{
		Task: &db.TestMockTaskStore{
			AppendTaskEventFunc: func(taskID, eventJSON, status string) error { return nil },
			GetTaskByTaskIDFunc: func(taskID string) (types.Task, error) {
				return types.Task{TaskID: taskID, DeviceID: 42, MonitorType: monitor.TypeMACAddress}, nil
			},
		},
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(id int) (types.Device, error) {
				return types.Device{ID: id, ConnectID: "abc123", MACAddress: stored}, nil
			},
			UpdateDeviceMACAddressFunc: func(connectID, mac string) error {
				if connectID != "abc123" {
					panic("MAC stored for the wrong device: " + connectID)
				}
				*gotMAC = mac
				return nil
			},
		},
		Stat: &db.TestMockStatStore{
			AddStatFunc: func(int, string, string, time.Time) error {
				*statCalled = true
				return nil
			},
		},
	}
}

func sendMAC(t *testing.T, store *db.DataStore, result string, rc int) {
	t.Helper()
	payload, _ := json.Marshal(map[string]any{"id": "task-1", "trigger": "end", "result": result, "rc": rc})
	if err := HandleTaskResponse(store, "openwrt/abc123/tx/task_response", payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestHandleTaskResponseStoresMACAddress(t *testing.T) {
	var got string
	var statCalled bool
	sendMAC(t, macStore("", &got, &statCalled), "AA:BB:CC:DD:EE:FF\n", 0)
	if got != "aa:bb:cc:dd:ee:ff" {
		t.Errorf("expected the normalized MAC to be stored, got %q", got)
	}
	if statCalled {
		t.Errorf("a MAC address is an identity, never a stats row")
	}
}

func TestHandleTaskResponseLeavesAnUnchangedMACAlone(t *testing.T) {
	var got string
	var statCalled bool
	sendMAC(t, macStore("aa:bb:cc:dd:ee:ff", &got, &statCalled), "aa:bb:cc:dd:ee:ff\n", 0)
	if got != "" {
		t.Errorf("an unchanged MAC must not be written again, got %q", got)
	}
}

func TestHandleTaskResponseTakesOverAChangedMAC(t *testing.T) {
	var got string
	var statCalled bool
	sendMAC(t, macStore("aa:bb:cc:dd:ee:ff", &got, &statCalled), "11:22:33:44:55:66\n", 0)
	if got != "11:22:33:44:55:66" {
		t.Errorf("the device is the source of truth - a changed MAC is taken over, got %q", got)
	}
}

func TestHandleTaskResponseIgnoresAnInvalidOrFailedMACRead(t *testing.T) {
	for name, tc := range map[string]struct {
		result string
		rc     int
	}{
		"cat failed": {"cat: can't open '/sys/class/net/eth0/address'", 1},
		"not a MAC":  {"hello", 0},
		"all zero":   {"00:00:00:00:00:00", 0},
		"empty":      {"", 0},
	} {
		t.Run(name, func(t *testing.T) {
			var got string
			var statCalled bool
			sendMAC(t, macStore("", &got, &statCalled), tc.result, tc.rc)
			if got != "" {
				t.Errorf("nothing may be stored, got %q", got)
			}
		})
	}
}

func TestHandleTaskResponseSurvivesStoreFailuresWhileRecordingTheMAC(t *testing.T) {
	// A failing device lookup or update is only logged: the task_response
	// was already stored and must not be reported as failed.
	updateCalled := false
	lookupFails := macStore("", new(string), new(bool))
	lookupFails.Device = &db.TestMockDeviceStore{
		GetDeviceByIDFunc: func(int) (types.Device, error) { return types.Device{}, errors.New("boom") },
		UpdateDeviceMACAddressFunc: func(string, string) error {
			updateCalled = true
			return nil
		},
	}
	sendMAC(t, lookupFails, "aa:bb:cc:dd:ee:ff", 0)
	if updateCalled {
		t.Errorf("without the device there is nothing to update")
	}

	updateFails := macStore("", new(string), new(bool))
	updateFails.Device = &db.TestMockDeviceStore{
		GetDeviceByIDFunc:          func(id int) (types.Device, error) { return types.Device{ID: id, ConnectID: "abc123"}, nil },
		UpdateDeviceMACAddressFunc: func(string, string) error { return errors.New("boom") },
	}
	sendMAC(t, updateFails, "aa:bb:cc:dd:ee:ff", 0)
}

func coresStore(stored int, gotCores *int, statCalled *bool) *db.DataStore {
	return &db.DataStore{
		Task: &db.TestMockTaskStore{
			AppendTaskEventFunc: func(taskID, eventJSON, status string) error { return nil },
			GetTaskByTaskIDFunc: func(taskID string) (types.Task, error) {
				return types.Task{TaskID: taskID, DeviceID: 42, MonitorType: monitor.TypeCPUCores}, nil
			},
		},
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(id int) (types.Device, error) {
				return types.Device{ID: id, ConnectID: "abc123", CPUCores: stored}, nil
			},
			UpdateDeviceCPUCoresFunc: func(connectID string, cores int) error {
				if connectID != "abc123" {
					panic("CPU count stored for the wrong device: " + connectID)
				}
				*gotCores = cores
				return nil
			},
		},
		Stat: &db.TestMockStatStore{
			AddStatFunc: func(int, string, string, time.Time) error {
				*statCalled = true
				return nil
			},
		},
	}
}

func TestHandleTaskResponseStoresCPUCores(t *testing.T) {
	var got int
	var statCalled bool
	sendMAC(t, coresStore(0, &got, &statCalled), "4\n", 0)
	if got != 4 {
		t.Errorf("expected 4 cores to be stored, got %d", got)
	}
	if statCalled {
		t.Errorf("a CPU count is an identity, never a stats row")
	}
}

func TestHandleTaskResponseLeavesAnUnchangedCPUCountAlone(t *testing.T) {
	var got int
	var statCalled bool
	sendMAC(t, coresStore(4, &got, &statCalled), "4\n", 0)
	if got != 0 {
		t.Errorf("an unchanged count must not be written again, got %d", got)
	}
}

func TestHandleTaskResponseTakesOverAChangedCPUCount(t *testing.T) {
	var got int
	var statCalled bool
	sendMAC(t, coresStore(2, &got, &statCalled), "4\n", 0)
	if got != 4 {
		t.Errorf("the device is the source of truth - a changed count is taken over, got %d", got)
	}
}

func TestHandleTaskResponseIgnoresAnInvalidOrFailedCPUCountRead(t *testing.T) {
	for name, tc := range map[string]struct {
		result string
		rc     int
	}{
		"grep found nothing": {"0", 1},
		"not a number":       {"many", 0},
		"zero":               {"0", 0},
		"empty":              {"", 0},
	} {
		t.Run(name, func(t *testing.T) {
			var got int
			var statCalled bool
			sendMAC(t, coresStore(0, &got, &statCalled), tc.result, tc.rc)
			if got != 0 {
				t.Errorf("nothing may be stored, got %d", got)
			}
		})
	}
}

func TestHandleTaskResponseSurvivesStoreFailuresWhileRecordingCPUCores(t *testing.T) {
	lookupFails := coresStore(0, new(int), new(bool))
	lookupFails.Device = &db.TestMockDeviceStore{
		GetDeviceByIDFunc: func(int) (types.Device, error) { return types.Device{}, errors.New("boom") },
	}
	sendMAC(t, lookupFails, "4", 0)

	updateFails := coresStore(0, new(int), new(bool))
	updateFails.Device = &db.TestMockDeviceStore{
		GetDeviceByIDFunc:        func(id int) (types.Device, error) { return types.Device{ID: id, ConnectID: "abc123"}, nil },
		UpdateDeviceCPUCoresFunc: func(string, int) error { return errors.New("boom") },
	}
	sendMAC(t, updateFails, "4", 0)
}

func ipStore(stored []types.DeviceIP, got *[]types.DeviceIP, wrote *bool, statCalled *bool) *db.DataStore {
	return &db.DataStore{
		Task: &db.TestMockTaskStore{
			AppendTaskEventFunc: func(taskID, eventJSON, status string) error { return nil },
			GetTaskByTaskIDFunc: func(taskID string) (types.Task, error) {
				return types.Task{TaskID: taskID, DeviceID: 42, MonitorType: monitor.TypeIPAddresses}, nil
			},
		},
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(id int) (types.Device, error) {
				return types.Device{ID: id, ConnectID: "abc123", IPAddresses: stored}, nil
			},
			UpdateDeviceIPAddressesFunc: func(id int, ips []types.DeviceIP) error {
				if id != 42 {
					panic("addresses stored for the wrong device")
				}
				*wrote = true
				*got = ips
				return nil
			},
		},
		Stat: &db.TestMockStatStore{
			AddStatFunc: func(int, string, string, time.Time) error {
				*statCalled = true
				return nil
			},
		},
	}
}

const ipOutput = "2: br-lan    inet 192.168.1.5/24 brd 192.168.1.255 scope global br-lan\n"

func TestHandleTaskResponseStoresIPAddresses(t *testing.T) {
	var got []types.DeviceIP
	var wrote, statCalled bool
	sendMAC(t, ipStore(nil, &got, &wrote, &statCalled), ipOutput, 0)
	if len(got) != 1 || got[0].Address != "192.168.1.5" || got[0].Interface != "br-lan" || got[0].Prefix != 24 {
		t.Errorf("unexpected addresses stored: %+v", got)
	}
	if statCalled {
		t.Errorf("addresses are never a stats row")
	}
}

func TestHandleTaskResponseOnlyWritesChangedIPAddresses(t *testing.T) {
	stored := []types.DeviceIP{{Interface: "br-lan", Address: "192.168.1.5", Prefix: 24, Family: "ipv4"}}
	var got []types.DeviceIP
	var wrote, statCalled bool
	sendMAC(t, ipStore(stored, &got, &wrote, &statCalled), ipOutput, 0)
	if wrote {
		t.Errorf("unchanged addresses must not be written again")
	}
	sendMAC(t, ipStore(nil, &got, &wrote, &statCalled), "\n", 0)
	if wrote {
		t.Errorf("no addresses before and after is no change")
	}
	sendMAC(t, ipStore(stored, &got, &wrote, &statCalled), "\n", 0)
	if !wrote || len(got) != 0 {
		t.Errorf("a lost address must be cleared, wrote=%v got=%+v", wrote, got)
	}
}

func TestHandleTaskResponseIgnoresAFailedIPRead(t *testing.T) {
	for name, tc := range map[string]struct {
		result string
		rc     int
	}{"command failed": {"", 1}, "error text": {"ip: not found", 0}} {
		t.Run(name, func(t *testing.T) {
			var got []types.DeviceIP
			var wrote, statCalled bool
			stored := []types.DeviceIP{{Interface: "br-lan", Address: "192.168.1.5", Family: "ipv4"}}
			sendMAC(t, ipStore(stored, &got, &wrote, &statCalled), tc.result, tc.rc)
			if wrote {
				t.Errorf("a failed read must keep the stored addresses")
			}
		})
	}
}

func TestRecordWifiClientsWritesRawRowsAndPresence(t *testing.T) {
	t.Setenv(config.ENV_WIFI_CLIENT_MAC_HASHING, "1")
	var gotRows []types.WifiClient
	store := &db.DataStore{
		WifiClient: &db.TestMockWifiClientStore{
			AddWifiClientsFunc: func(rows []types.WifiClient) error { gotRows = rows; return nil },
		},
	}

	output := "===\n" +
		"phy0-ap0 ESSID: \"Office\"\n" +
		"         Mode: Master  Channel: 1 (2.412 GHz)  HT Mode: null\n" +
		"         Supports VAPs: yes  PHY name: phy0\n" +
		"\n" +
		"90:70:69:4F:86:50  -69 dBm / -101 dBm (SNR 32)  590 ms ago\n" +
		"80:B5:4E:65:75:58  -57 dBm / -101 dBm (SNR 44)  7770 ms ago\n" +
		"===\n" +
		"phy0-ap1 ESSID: \"Guest\"\n" +
		"         Mode: Master  Channel: 36 (5.180 GHz)  HT Mode: null\n" +
		"         Supports VAPs: yes  PHY name: phy0\n" +
		"\n"

	recordWifiClients(store, 7, output)

	// 2 clients on Office + one presence row for the zero-client Guest SSID.
	if len(gotRows) != 3 {
		t.Fatalf("expected 2 client rows + 1 presence row, got %+v", gotRows)
	}
	if gotRows[0].SSID != "Office" || gotRows[0].Band != "2g" || gotRows[0].DeviceID != 7 {
		t.Errorf("raw row carries ssid/band/device, got %+v", gotRows[0])
	}
	if gotRows[0].MAC == "90:70:69:4F:86:50" {
		t.Errorf("MAC should be hashed, got the raw %q", gotRows[0].MAC)
	}
	if gotRows[0].MAC == gotRows[1].MAC {
		t.Errorf("distinct MACs should hash distinctly, both got %q", gotRows[0].MAC)
	}
	if gotRows[2].MAC != "" || gotRows[2].SSID != "Guest" || gotRows[2].Band != "5g" {
		t.Errorf("the zero-client SSID should be a presence row (empty MAC), got %+v", gotRows[2])
	}
}

func TestRecordWifiClientsStoresRawMACWhenHashingDisabled(t *testing.T) {
	t.Setenv(config.ENV_WIFI_CLIENT_MAC_HASHING, "0")
	var gotRows []types.WifiClient
	store := &db.DataStore{
		WifiClient: &db.TestMockWifiClientStore{
			AddWifiClientsFunc: func(rows []types.WifiClient) error { gotRows = rows; return nil },
		},
	}
	recordWifiClients(store, 7, "===\nphy0-ap0 ESSID: \"Office\"\n         Mode: Master  Channel: 1 (2.412 GHz)\n         Supports VAPs: yes\n\n90:70:69:4F:86:50  -69 dBm / -101 dBm\n")
	if len(gotRows) != 1 || gotRows[0].MAC != "90:70:69:4F:86:50" {
		t.Errorf("raw MAC should be stored when hashing is off, got %+v", gotRows)
	}
}
