package mqttservice

import (
	"encoding/json"
	"testing"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/types"
)

func upgradeTopic(id string) string {
	return config.MQTT_TOPIC_PREFIX + id + config.MQTT_TOPIC_TX_UPGRADE_RESPONSE
}

func TestHandleUpgradeResponseEventMapping(t *testing.T) {
	cases := []struct {
		event    string
		errorMsg string
		want     string
	}{
		{"rcv", "", config.TASK_STATUS_RECEIVED},
		{"start", "", config.TASK_STATUS_STARTED},
		{"preflight", "", config.TASK_STATUS_STARTED},
		{"download", "", config.TASK_STATUS_STARTED},
		{"verify", "", config.TASK_STATUS_STARTED},
		{"compat", "", config.TASK_STATUS_STARTED},
		{"apply", "", config.TASK_STATUS_UPGRADING},
		{"end", "", config.TASK_STATUS_UPGRADING},
		{"apply", "not enough RAM", config.TASK_STATUS_FAILED},
		{"compat", "config cannot be preserved", config.TASK_STATUS_FAILED},
	}
	for _, c := range cases {
		var gotStatus string
		store := &db.DataStore{Task: &db.TestMockTaskStore{
			AppendTaskEventFunc: func(taskID string, eventJSON string, status string) error {
				gotStatus = status
				return nil
			},
		}}
		payload, _ := json.Marshal(map[string]string{"id": "t1", "event": c.event, "error": c.errorMsg})
		if err := HandleUpgradeResponse(store, upgradeTopic("abc"), payload); err != nil {
			t.Fatalf("%s: unexpected error: %v", c.event, err)
		}
		if gotStatus != c.want {
			t.Errorf("%s (error=%q): status = %q, want %q", c.event, c.errorMsg, gotStatus, c.want)
		}
	}
}

func TestHandleUpgradeResponseDoesNotDowngradeFinishedTask(t *testing.T) {
	var gotStatus string
	store := &db.DataStore{Task: &db.TestMockTaskStore{
		GetTaskByTaskIDFunc: func(string) (types.Task, error) {
			return types.Task{Status: config.TASK_STATUS_FINISHED}, nil
		},
		AppendTaskEventFunc: func(taskID string, eventJSON string, status string) error {
			gotStatus = status
			return nil
		},
	}}
	payload := []byte(`{"id":"t1","event":"apply"}`)
	if err := HandleUpgradeResponse(store, upgradeTopic("abc"), payload); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotStatus != config.TASK_STATUS_FINISHED {
		t.Errorf("a replayed 'apply' must not downgrade a finished task, got %q", gotStatus)
	}
}

func TestCloseUpgradeTaskFinishesOnTargetVersion(t *testing.T) {
	task, _ := json.Marshal(types.AgentSystemUpgradePayload{ID: "t1", TargetVersion: "25.12.6"})
	var gotStatus string
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByConnectIDFunc: func(string) (types.Device, error) { return types.Device{ID: 42}, nil },
		},
		Task: &db.TestMockTaskStore{
			GetOpenUpgradeTaskFunc: func(int) (types.Task, error) {
				return types.Task{TaskID: "t1", Kind: config.TASK_KIND_SYSTEM_UPGRADE, PayloadJSON: string(task)}, nil
			},
			SetTaskStatusFunc: func(taskID string, status string) error { gotStatus = status; return nil },
		},
	}
	recordFirmwareVersionFromHeartbeat(store, "abc", "25.12.6")
	if gotStatus != config.TASK_STATUS_FINISHED {
		t.Errorf("expected finished on target version, got %q", gotStatus)
	}
}

func TestCloseUpgradeTaskFailsOnWrongVersion(t *testing.T) {
	task, _ := json.Marshal(types.AgentSystemUpgradePayload{ID: "t1", TargetVersion: "25.12.6"})
	var gotStatus string
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByConnectIDFunc: func(string) (types.Device, error) { return types.Device{ID: 42}, nil },
		},
		Task: &db.TestMockTaskStore{
			GetOpenUpgradeTaskFunc: func(int) (types.Task, error) {
				return types.Task{TaskID: "t1", Kind: config.TASK_KIND_SYSTEM_UPGRADE, PayloadJSON: string(task)}, nil
			},
			SetTaskStatusFunc: func(taskID string, status string) error { gotStatus = status; return nil },
		},
	}
	recordFirmwareVersionFromHeartbeat(store, "abc", "24.10.8")
	if gotStatus != config.TASK_STATUS_FAILED {
		t.Errorf("expected failed on wrong version, got %q", gotStatus)
	}
}

func TestCloseUpgradeTaskNoOpWithoutOpenTask(t *testing.T) {
	called := false
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByConnectIDFunc: func(string) (types.Device, error) { return types.Device{ID: 42}, nil },
		},
		Task: &db.TestMockTaskStore{
			GetOpenUpgradeTaskFunc: func(int) (types.Task, error) { return types.Task{}, db.ErrNotFound },
			SetTaskStatusFunc:      func(taskID string, status string) error { called = true; return nil },
		},
	}
	recordFirmwareVersionFromHeartbeat(store, "abc", "25.12.6")
	if called {
		t.Error("expected no status update without an open upgrade task")
	}
}

// A heartbeat that keeps reporting the pre-upgrade version while the device is
// still flashing (the agent reads `fw` once at startup, so it only changes
// after the reboot) must not resolve the open upgrade task - otherwise the
// still-flashing device is wrongly marked "failed".
func TestRecordFirmwareVersionIgnoresUnchangedVersionWhileFlashing(t *testing.T) {
	task, _ := json.Marshal(types.AgentSystemUpgradePayload{ID: "t1", TargetVersion: "25.12.6"})
	statusSet := false
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByConnectIDFunc: func(string) (types.Device, error) {
				return types.Device{ID: 42, FirmwareVersion: "25.12.5"}, nil
			},
		},
		Task: &db.TestMockTaskStore{
			GetOpenUpgradeTaskFunc: func(int) (types.Task, error) {
				return types.Task{TaskID: "t1", Kind: config.TASK_KIND_SYSTEM_UPGRADE, PayloadJSON: string(task)}, nil
			},
			SetTaskStatusFunc: func(taskID string, status string) error { statusSet = true; return nil },
		},
	}
	recordFirmwareVersionFromHeartbeat(store, "abc", "25.12.5")
	if statusSet {
		t.Error("a heartbeat reporting the unchanged (pre-upgrade) version must not close the task")
	}
}
