package task

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-playground/validator/v10"

	"controller/internal/agent"
	"controller/internal/config"
	"controller/internal/db"
	tasks_mgmt "controller/internal/tasks/mgmt"
	"controller/internal/types"
)

func packageUpgradeRequest(id, body string) (*httptest.ResponseRecorder, *http.Request) {
	req := httptest.NewRequest(http.MethodPost, "/api/devices/"+id+"/package_upgrade", bytes.NewReader([]byte(body)))
	req.SetPathValue("id", id)
	return httptest.NewRecorder(), req
}

func TestHandleCreatePackageUpgradeDispatchesAgentUpgrade(t *testing.T) {
	store := storeWithDevice(1, "abc123")
	var addedKind, addedPayload, addedMonitorType string
	var statuses []string
	store.Task = &db.TestMockTaskStore{
		AddTaskFunc: func(taskID string, deviceID int, kind, payloadJSON, monitorType string) (types.Task, error) {
			addedKind, addedPayload, addedMonitorType = kind, payloadJSON, monitorType
			return types.Task{TaskID: taskID, DeviceID: deviceID, Kind: kind, Status: config.TASK_STATUS_QUEUED}, nil
		},
		SetTaskStatusFunc: func(taskID, status string) error {
			statuses = append(statuses, status)
			return nil
		},
	}
	pub := &mockPublisher{}

	rec, req := packageUpgradeRequest("1", `{"package":"controller-agent"}`)
	HandleCreatePackageUpgrade(store, validator.New(), pub)(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	if addedKind != config.TASK_KIND_PACKAGE_UPGRADE {
		t.Errorf("expected kind %q, got %q", config.TASK_KIND_PACKAGE_UPGRADE, addedKind)
	}
	if addedMonitorType != "" {
		t.Errorf("a package upgrade is no monitoring task, got monitor type %q", addedMonitorType)
	}
	var payload types.AgentTaskPayload
	if err := json.Unmarshal([]byte(addedPayload), &payload); err != nil {
		t.Fatalf("payload is not valid JSON: %v", err)
	}
	if payload.Task != tasks_mgmt.PackageUpgradeCommandAgentUpgradeChained() {
		t.Errorf("an agent upgrade with an unknown bootstrap chains the bootstrap upgrade first, got %q", payload.Task)
	}
	if payload.Persist {
		t.Errorf("not persisted: the upgrade is detached, so the end event is sent before the agent restarts")
	}
	if len(payload.Triggers) != 2 || payload.Triggers[0] != "start" || payload.Triggers[1] != "end" {
		t.Errorf("start and end events expected, got %v", payload.Triggers)
	}
	if len(pub.calls) != 1 || pub.calls[0] != "abc123|"+config.TASK_KIND_PACKAGE_UPGRADE {
		t.Errorf("expected one publish to the device's task topic, got %v", pub.calls)
	}
	if len(statuses) != 1 || statuses[0] != config.TASK_STATUS_DISPATCHED {
		t.Errorf("the task is marked dispatched, got %v", statuses)
	}
}

func TestHandleCreatePackageUpgradeAgentUpgradeSkipsChainingWhenBootstrapCurrent(t *testing.T) {
	defer agent.SetLatestBootstrap("")

	agent.SetLatestBootstrap("1.0.1")
	store := storeWithDevice(1, "abc123")
	var addedPayload string
	store.Task = &db.TestMockTaskStore{
		AddTaskFunc: func(taskID string, deviceID int, kind, payloadJSON, monitorType string) (types.Task, error) {
			addedPayload = payloadJSON
			return types.Task{TaskID: taskID, DeviceID: deviceID, Kind: kind, Status: config.TASK_STATUS_QUEUED}, nil
		},
		SetTaskStatusFunc: func(taskID, status string) error { return nil },
	}
	// A device whose bootstrap is reported and current skips the chained upgrade.
	store.Device = &db.TestMockDeviceStore{
		GetDeviceByIDFunc: func(int) (types.Device, error) {
			return types.Device{ID: 1, ConnectID: "abc123", BootstrapVersion: "1.0.1"}, nil
		},
	}
	pub := &mockPublisher{}

	rec, req := packageUpgradeRequest("1", `{"package":"controller-agent"}`)
	HandleCreatePackageUpgrade(store, validator.New(), pub)(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var payload types.AgentTaskPayload
	if err := json.Unmarshal([]byte(addedPayload), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Task != tasks_mgmt.PackageUpgradeCommandAgentUpgrade() {
		t.Errorf("an agent upgrade with a current bootstrap uses the bare entry point, got %q", payload.Task)
	}
}

func TestHandleCreatePackageUpgradeGenericPackage(t *testing.T) {
	store := storeWithDevice(1, "abc123")
	var addedPayload string
	store.Task = &db.TestMockTaskStore{
		AddTaskFunc: func(taskID string, deviceID int, kind, payloadJSON, monitorType string) (types.Task, error) {
			addedPayload = payloadJSON
			return types.Task{TaskID: taskID, DeviceID: deviceID, Kind: kind, Status: config.TASK_STATUS_QUEUED}, nil
		},
		SetTaskStatusFunc: func(taskID, status string) error { return nil },
	}
	pub := &mockPublisher{}

	rec, req := packageUpgradeRequest("1", `{"package":"some-lib"}`)
	HandleCreatePackageUpgrade(store, validator.New(), pub)(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var payload types.AgentTaskPayload
	if err := json.Unmarshal([]byte(addedPayload), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Task != tasks_mgmt.PackageUpgradeCommand("some-lib") {
		t.Errorf("a non-agent package upgrade is a plain foreground apk upgrade, got %q", payload.Task)
	}
}

func TestHandleCreatePackageUpgradeRejectsMissingPackage(t *testing.T) {
	store := storeWithDevice(1, "abc123")
	store.Task = &db.TestMockTaskStore{}
	rec, req := packageUpgradeRequest("1", `{}`)
	HandleCreatePackageUpgrade(store, validator.New(), &mockPublisher{})(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleCreatePackageUpgradeRejectsInvalidPackageName(t *testing.T) {
	store := storeWithDevice(1, "abc123")
	store.Task = &db.TestMockTaskStore{}
	rec, req := packageUpgradeRequest("1", `{"package":"controller-agent; reboot"}`)
	HandleCreatePackageUpgrade(store, validator.New(), &mockPublisher{})(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for a shell-injection package name, got %d", rec.Code)
	}
}

func TestHandleCreatePackageUpgradeRefusesAnOfflineDevice(t *testing.T) {
	store := storeWithDevice(1, "abc123")
	stored := false
	store.Task = &db.TestMockTaskStore{
		AddTaskFunc: func(string, int, string, string, string) (types.Task, error) {
			stored = true
			return types.Task{}, nil
		},
	}
	pub := &offlinePublisher{}

	rec, req := packageUpgradeRequest("1", `{"package":"controller-agent"}`)
	HandleCreatePackageUpgrade(store, validator.New(), pub)(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d", rec.Code)
	}
	if stored || len(pub.calls) != 0 {
		t.Errorf("nothing may be stored or published for an offline device (stored=%v, publishes=%v)", stored, pub.calls)
	}
}

func TestHandleCreatePackageUpgradeUnknownDeviceReturns404(t *testing.T) {
	rec, req := packageUpgradeRequest("99", `{"package":"controller-agent"}`)
	HandleCreatePackageUpgrade(storeWithDevice(1, "abc123"), validator.New(), &mockPublisher{})(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleCreatePackageUpgradeInvalidIDReturns400(t *testing.T) {
	rec, req := packageUpgradeRequest("abc", `{"package":"controller-agent"}`)
	HandleCreatePackageUpgrade(storeWithDevice(1, "abc123"), validator.New(), &mockPublisher{})(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleCreatePackageUpgradeDeviceLookupFailureReturns500(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		GetDeviceByIDFunc: func(int) (types.Device, error) { return types.Device{}, errStoreFailure },
	}}
	rec, req := packageUpgradeRequest("1", `{"package":"controller-agent"}`)
	HandleCreatePackageUpgrade(store, validator.New(), &mockPublisher{})(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
}

func TestHandleCreatePackageUpgradeRejectsActiveFirmwareUpgrade(t *testing.T) {
	store := storeWithDevice(1, "abc123")
	store.Task = &db.TestMockTaskStore{
		HasActiveTaskOfKindFunc: func(deviceID int, kind string) (bool, error) {
			return kind == config.TASK_KIND_SYSTEM_UPGRADE, nil
		},
	}
	pub := &mockPublisher{}

	rec, req := packageUpgradeRequest("1", `{"package":"controller-agent"}`)
	HandleCreatePackageUpgrade(store, validator.New(), pub)(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for an in-flight firmware upgrade, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(pub.calls) != 0 {
		t.Errorf("nothing may be published while an upgrade is active, got %v", pub.calls)
	}
}

func TestHandleCreatePackageUpgradeRejectsActivePackageUpgrade(t *testing.T) {
	store := storeWithDevice(1, "abc123")
	store.Task = &db.TestMockTaskStore{
		HasActiveTaskOfKindFunc: func(deviceID int, kind string) (bool, error) {
			return kind == config.TASK_KIND_PACKAGE_UPGRADE, nil
		},
	}
	pub := &mockPublisher{}

	rec, req := packageUpgradeRequest("1", `{"package":"controller-agent"}`)
	HandleCreatePackageUpgrade(store, validator.New(), pub)(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for a second package upgrade, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(pub.calls) != 0 {
		t.Errorf("nothing may be published while a package upgrade is active, got %v", pub.calls)
	}
}

func TestHandleCreatePackageUpgradeRejectsActiveReboot(t *testing.T) {
	store := storeWithDevice(1, "abc123")
	rebootPayload, _ := json.Marshal(types.AgentTaskPayload{ID: "r", Task: tasks_mgmt.TASK_COMMAND_REBOOT})
	store.Task = &db.TestMockTaskStore{
		ListActiveTasksFunc: func(ids []int) ([]types.Task, error) {
			return []types.Task{{DeviceID: 1, Kind: config.TASK_KIND_GENERIC, PayloadJSON: string(rebootPayload)}}, nil
		},
	}
	pub := &mockPublisher{}

	rec, req := packageUpgradeRequest("1", `{"package":"controller-agent"}`)
	HandleCreatePackageUpgrade(store, validator.New(), pub)(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for an in-flight reboot, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(pub.calls) != 0 {
		t.Errorf("nothing may be published while a reboot is active, got %v", pub.calls)
	}
}

func TestHandleCreatePackageUpgradePublishFailureIsReportedNotHidden(t *testing.T) {
	store := storeWithDevice(1, "abc123")
	var last string
	store.Task = &db.TestMockTaskStore{
		AddTaskFunc: func(taskID string, deviceID int, kind, payloadJSON, monitorType string) (types.Task, error) {
			return types.Task{TaskID: taskID, Status: config.TASK_STATUS_QUEUED}, nil
		},
		SetTaskStatusFunc: func(taskID, status string) error {
			last = status
			return nil
		},
	}
	pub := &mockPublisher{PublishFunc: func(string, string, string) error { return errStoreFailure }}

	rec, req := packageUpgradeRequest("1", `{"package":"controller-agent"}`)
	HandleCreatePackageUpgrade(store, validator.New(), pub)(rec, req)

	if rec.Code != http.StatusAccepted || last != config.TASK_STATUS_FAILED {
		t.Errorf("a failed publish is 202 with the task marked failed, got %d / %q", rec.Code, last)
	}
}
