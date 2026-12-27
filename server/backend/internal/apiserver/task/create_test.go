package task

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-playground/validator/v10"

	"controller/internal/config"
	"controller/internal/db"
	tasks_mgmt "controller/internal/tasks/mgmt"
	"controller/internal/types"
)

var errStoreFailure = errors.New("store failure")

type mockPublisher struct {
	PublishFunc func(connectID, kind, payloadJSON string) error
	calls       []string
}

func (m *mockPublisher) Publish(connectID, kind, payloadJSON string) error {
	m.calls = append(m.calls, connectID+"|"+kind)
	if m.PublishFunc != nil {
		return m.PublishFunc(connectID, kind, payloadJSON)
	}
	return nil
}

// IsDeviceConnected: manual, on-demand task dispatch (this package) doesn't
// gate on device connectivity the way internal/scheduler does - only
// implemented here to satisfy mqttservice.Publisher.
func (m *mockPublisher) IsDeviceConnected(connectID string) bool {
	return true
}

func storeWithDevice(id int, connectID string) *db.DataStore {
	return &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(reqID int) (types.Device, error) {
				if reqID != id {
					return types.Device{}, db.ErrNotFound
				}
				return types.Device{ID: id, ConnectID: connectID}, nil
			},
		},
	}
}

// storeWithManagedDevice is storeWithDevice plus a linked hardware model -
// HandleCreateConfig requires this (see respondWithDispatch's
// requireManaged), HandleCreateGeneric doesn't care either way.
func storeWithManagedDevice(id int, connectID, model string) *db.DataStore {
	return &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(reqID int) (types.Device, error) {
				if reqID != id {
					return types.Device{}, db.ErrNotFound
				}
				return types.Device{ID: id, ConnectID: connectID, Model: &model}, nil
			},
		},
	}
}

func TestHandleCreateGenericDispatchesAndMarksStatus(t *testing.T) {
	store := storeWithDevice(1, "abc123")
	var addedKind, addedPayload string
	var setStatusCalls []string
	store.Task = &db.TestMockTaskStore{
		AddTaskFunc: func(taskID string, deviceID int, kind, payloadJSON, monitorType string) (types.Task, error) {
			addedKind, addedPayload = kind, payloadJSON
			return types.Task{TaskID: taskID, DeviceID: deviceID, Kind: kind, PayloadJSON: payloadJSON, Status: "queued"}, nil
		},
		SetTaskStatusFunc: func(taskID, status string) error {
			setStatusCalls = append(setStatusCalls, taskID+"|"+status)
			return nil
		},
	}
	pub := &mockPublisher{}

	body, _ := json.Marshal(types.GenericTaskRequest{Task: "uptime", Triggers: []string{"end"}})
	req := httptest.NewRequest(http.MethodPost, "/api/devices/1/tasks", bytes.NewReader(body))
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()

	HandleCreateGeneric(store, validator.New(), pub)(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	if addedKind != config.TASK_KIND_GENERIC {
		t.Errorf("expected kind %q, got %q", config.TASK_KIND_GENERIC, addedKind)
	}
	if !bytes.Contains([]byte(addedPayload), []byte(`"task":"uptime"`)) {
		t.Errorf("expected payload to contain the task command, got %s", addedPayload)
	}
	if len(pub.calls) != 1 || pub.calls[0] != "abc123|generic" {
		t.Errorf("expected publish to be called once for connect_id abc123, got %v", pub.calls)
	}
	if len(setStatusCalls) != 1 {
		t.Errorf("expected task status to be set to dispatched once, got %v", setStatusCalls)
	}

	var respTask types.Task
	if err := json.Unmarshal(rec.Body.Bytes(), &respTask); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if respTask.Status != config.TASK_STATUS_DISPATCHED {
		t.Errorf("expected response status %q, got %q", config.TASK_STATUS_DISPATCHED, respTask.Status)
	}
}

func TestHandleCreateGenericPersistFieldPassesThrough(t *testing.T) {
	for _, tc := range []struct {
		name          string
		reqPersist    bool
		wantInPayload bool
	}{
		{name: "omitted defaults to false and is left out of the payload", reqPersist: false, wantInPayload: false},
		{name: "explicit true passes through to the payload", reqPersist: true, wantInPayload: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := storeWithDevice(1, "abc123")
			var addedPayload string
			store.Task = &db.TestMockTaskStore{
				AddTaskFunc: func(taskID string, deviceID int, kind, payloadJSON, monitorType string) (types.Task, error) {
					addedPayload = payloadJSON
					return types.Task{TaskID: taskID, DeviceID: deviceID, Kind: kind, PayloadJSON: payloadJSON, Status: "queued"}, nil
				},
				SetTaskStatusFunc: func(taskID, status string) error { return nil },
			}
			pub := &mockPublisher{}

			body, _ := json.Marshal(types.GenericTaskRequest{Task: "uptime", Persist: tc.reqPersist})
			req := httptest.NewRequest(http.MethodPost, "/api/devices/1/tasks", bytes.NewReader(body))
			req.SetPathValue("id", "1")
			rec := httptest.NewRecorder()

			HandleCreateGeneric(store, validator.New(), pub)(rec, req)

			if rec.Code != http.StatusCreated {
				t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
			}
			gotInPayload := bytes.Contains([]byte(addedPayload), []byte(`"persist":true`))
			if gotInPayload != tc.wantInPayload {
				t.Errorf("expected persist:true present=%v in payload, got %s", tc.wantInPayload, addedPayload)
			}
		})
	}
}

func TestHandleCreateGenericRejectsMissingTask(t *testing.T) {
	store := storeWithDevice(1, "abc123")
	store.Task = &db.TestMockTaskStore{}

	req := httptest.NewRequest(http.MethodPost, "/api/devices/1/tasks", bytes.NewReader([]byte(`{}`)))
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	HandleCreateGeneric(store, validator.New(), &mockPublisher{})(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleCreateGenericUnknownDeviceReturns404(t *testing.T) {
	store := storeWithDevice(1, "abc123")
	store.Task = &db.TestMockTaskStore{}

	body, _ := json.Marshal(types.GenericTaskRequest{Task: "uptime"})
	req := httptest.NewRequest(http.MethodPost, "/api/devices/99/tasks", bytes.NewReader(body))
	req.SetPathValue("id", "99")
	rec := httptest.NewRecorder()
	HandleCreateGeneric(store, validator.New(), &mockPublisher{})(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleCreateGenericPublishFailureMarksTaskFailed(t *testing.T) {
	store := storeWithDevice(1, "abc123")
	var setStatusCalls []string
	store.Task = &db.TestMockTaskStore{
		AddTaskFunc: func(taskID string, deviceID int, kind, payloadJSON, monitorType string) (types.Task, error) {
			return types.Task{TaskID: taskID, DeviceID: deviceID, Kind: kind, Status: config.TASK_STATUS_QUEUED}, nil
		},
		SetTaskStatusFunc: func(taskID, status string) error {
			setStatusCalls = append(setStatusCalls, status)
			return nil
		},
	}
	pub := &mockPublisher{PublishFunc: func(connectID, kind, payloadJSON string) error { return errStoreFailure }}

	body, _ := json.Marshal(types.GenericTaskRequest{Task: "uptime"})
	req := httptest.NewRequest(http.MethodPost, "/api/devices/1/tasks", bytes.NewReader(body))
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	HandleCreateGeneric(store, validator.New(), pub)(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 (accepted but dispatch failed), got %d: %s", rec.Code, rec.Body.String())
	}
	if len(setStatusCalls) != 1 || setStatusCalls[0] != config.TASK_STATUS_FAILED {
		t.Errorf("expected task status to be set to %q once when publish fails, got %v", config.TASK_STATUS_FAILED, setStatusCalls)
	}

	var respTask types.Task
	if err := json.Unmarshal(rec.Body.Bytes(), &respTask); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if respTask.Status != config.TASK_STATUS_FAILED {
		t.Errorf("expected task to be marked failed, got %q", respTask.Status)
	}
}

func TestHandleCreateConfigDispatches(t *testing.T) {
	store := storeWithManagedDevice(1, "abc123", "OWRT-Controller Test AP (DSA, 1 NIC)")
	var addedKind string
	store.Task = &db.TestMockTaskStore{
		AddTaskFunc: func(taskID string, deviceID int, kind, payloadJSON, monitorType string) (types.Task, error) {
			addedKind = kind
			return types.Task{TaskID: taskID, DeviceID: deviceID, Kind: kind, Status: config.TASK_STATUS_QUEUED}, nil
		},
		SetTaskStatusFunc: func(taskID, status string) error { return nil },
	}
	pub := &mockPublisher{}

	body, _ := json.Marshal(types.ConfigUpdateRequest{
		Files: map[string]string{"/etc/config/system": "config system\n"},
		Apply: []string{"/etc/init.d/system reload"},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/devices/1/config", bytes.NewReader(body))
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	HandleCreateConfig(store, validator.New(), pub)(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	if addedKind != config.TASK_KIND_CONFIG {
		t.Errorf("expected kind %q, got %q", config.TASK_KIND_CONFIG, addedKind)
	}
	if len(pub.calls) != 1 || pub.calls[0] != "abc123|config" {
		t.Errorf("expected publish to be called once for connect_id abc123 with kind config, got %v", pub.calls)
	}
}

func TestHandleCreateConfigRejectsUnmanagedDevice(t *testing.T) {
	store := storeWithDevice(1, "abc123") // no hardware model linked
	store.Task = &db.TestMockTaskStore{}

	body, _ := json.Marshal(types.ConfigUpdateRequest{
		Files: map[string]string{"/etc/config/system": "config system\n"},
		Apply: []string{"/etc/init.d/system reload"},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/devices/1/config", bytes.NewReader(body))
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	pub := &mockPublisher{}
	HandleCreateConfig(store, validator.New(), pub)(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(pub.calls) != 0 {
		t.Errorf("expected no task to be published to an unmanaged device, got %v", pub.calls)
	}
}

func TestHandleCreateConfigRejectsMissingFiles(t *testing.T) {
	store := storeWithDevice(1, "abc123")
	store.Task = &db.TestMockTaskStore{}

	req := httptest.NewRequest(http.MethodPost, "/api/devices/1/config", bytes.NewReader([]byte(`{}`)))
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	HandleCreateConfig(store, validator.New(), &mockPublisher{})(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func rebootRequest(id string) (*httptest.ResponseRecorder, *http.Request) {
	req := httptest.NewRequest(http.MethodPost, "/api/devices/"+id+"/reboot", nil)
	req.SetPathValue("id", id)
	return httptest.NewRecorder(), req
}

func TestHandleCreateRebootSendsAPersistedRebootCommandAsAGenericTask(t *testing.T) {
	// storeWithDevice has no hardware model: an unmanaged device can be rebooted too
	store := storeWithDevice(1, "abc123")
	var addedKind, addedPayload, addedMonitorType string
	var statuses []string
	store.Task = &db.TestMockTaskStore{
		AddTaskFunc: func(taskID string, deviceID int, kind, payloadJSON, monitorType string) (types.Task, error) {
			addedKind, addedPayload, addedMonitorType = kind, payloadJSON, monitorType
			return types.Task{TaskID: taskID, DeviceID: deviceID, Kind: kind, Status: "queued"}, nil
		},
		SetTaskStatusFunc: func(taskID, status string) error {
			statuses = append(statuses, status)
			return nil
		},
	}
	pub := &mockPublisher{}

	rec, req := rebootRequest("1")
	HandleCreateReboot(store, pub)(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	if addedKind != config.TASK_KIND_GENERIC {
		t.Errorf("a reboot travels as a generic task (rx/task), got kind %q", addedKind)
	}
	if addedMonitorType != "" {
		t.Errorf("a reboot is no monitoring task, got monitor type %q", addedMonitorType)
	}
	var payload types.AgentTaskPayload
	if err := json.Unmarshal([]byte(addedPayload), &payload); err != nil {
		t.Fatalf("payload is not valid JSON: %v", err)
	}
	if payload.Task != tasks_mgmt.TASK_COMMAND_REBOOT {
		t.Errorf("the device runs the command 'reboot && sleep 30', got %q", payload.Task)
	}
	if !payload.Persist {
		t.Errorf("persisted: the agent has to find the task again after the reboot to report it done")
	}
	if len(payload.Triggers) != 2 || payload.Triggers[0] != "start" || payload.Triggers[1] != "end" {
		t.Errorf("start and end events expected, got %v", payload.Triggers)
	}
	if len(pub.calls) != 1 || pub.calls[0] != "abc123|generic" {
		t.Errorf("expected one publish to the device's task topic, got %v", pub.calls)
	}
	if len(statuses) != 1 || statuses[0] != config.TASK_STATUS_DISPATCHED {
		t.Errorf("the task is marked dispatched, got %v", statuses)
	}
}

func TestHandleCreateRebootRefusesAnOfflineDevice(t *testing.T) {
	store := storeWithDevice(1, "abc123")
	stored := false
	store.Task = &db.TestMockTaskStore{
		AddTaskFunc: func(string, int, string, string, string) (types.Task, error) {
			stored = true
			return types.Task{}, nil
		},
	}
	pub := &offlinePublisher{}

	rec, req := rebootRequest("1")
	HandleCreateReboot(store, pub)(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d", rec.Code)
	}
	if stored || len(pub.calls) != 0 {
		t.Errorf("nothing may be stored or published for an offline device (stored=%v, publishes=%v)", stored, pub.calls)
	}
}

func TestHandleCreateRebootUnknownDeviceReturns404(t *testing.T) {
	rec, req := rebootRequest("99")
	HandleCreateReboot(storeWithDevice(1, "abc123"), &mockPublisher{})(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleCreateRebootInvalidIDReturns400(t *testing.T) {
	rec, req := rebootRequest("abc")
	HandleCreateReboot(storeWithDevice(1, "abc123"), &mockPublisher{})(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleCreateRebootDeviceLookupFailureReturns500(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		GetDeviceByIDFunc: func(int) (types.Device, error) { return types.Device{}, errStoreFailure },
	}}
	rec, req := rebootRequest("1")
	HandleCreateReboot(store, &mockPublisher{})(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
}

// activeUpgradeStore is storeWithDevice with a task store that reports an
// in-flight firmware-upgrade for every device - the shared management-task lock
// should refuse any management dispatch on it.
func activeUpgradeStore(managed bool) *db.DataStore {
	s := storeWithDevice(1, "abc123")
	if managed {
		model := "OWRT-Controller Test AP (DSA, 1 NIC)"
		s = storeWithManagedDevice(1, "abc123", model)
	}
	s.Task = &db.TestMockTaskStore{
		HasActiveTaskOfKindFunc: func(deviceID int, kind string) (bool, error) {
			return kind == config.TASK_KIND_SYSTEM_UPGRADE, nil
		},
	}
	return s
}

func TestHandleCreateGenericRejectsActiveUpgrade(t *testing.T) {
	store := activeUpgradeStore(false)
	pub := &mockPublisher{}

	body, _ := json.Marshal(types.GenericTaskRequest{Task: "uptime"})
	req := httptest.NewRequest(http.MethodPost, "/api/devices/1/tasks", bytes.NewReader(body))
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	HandleCreateGeneric(store, validator.New(), pub)(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for an in-flight upgrade, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(pub.calls) != 0 {
		t.Errorf("nothing may be published while an upgrade is active, got %v", pub.calls)
	}
}

func TestHandleCreateConfigRejectsActiveUpgrade(t *testing.T) {
	store := activeUpgradeStore(true)
	pub := &mockPublisher{}

	body, _ := json.Marshal(types.ConfigUpdateRequest{
		Files: map[string]string{"/etc/config/system": "config system\n"},
		Apply: []string{"/etc/init.d/system reload"},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/devices/1/config", bytes.NewReader(body))
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	HandleCreateConfig(store, validator.New(), pub)(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for an in-flight upgrade, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(pub.calls) != 0 {
		t.Errorf("nothing may be published while an upgrade is active, got %v", pub.calls)
	}
}

func TestHandleCreateRebootRejectsActiveUpgrade(t *testing.T) {
	store := activeUpgradeStore(false)
	pub := &mockPublisher{}

	rec, req := rebootRequest("1")
	HandleCreateReboot(store, pub)(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for an in-flight upgrade, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(pub.calls) != 0 {
		t.Errorf("nothing may be published while an upgrade is active, got %v", pub.calls)
	}
}

// activePackageUpgradeStore is storeWithDevice with a task store that reports an
// in-flight package-upgrade for every device - a package upgrade is one of the
// three disruptive tasks the shared lock excludes.
func activePackageUpgradeStore(managed bool) *db.DataStore {
	s := storeWithDevice(1, "abc123")
	if managed {
		model := "OWRT-Controller Test AP (DSA, 1 NIC)"
		s = storeWithManagedDevice(1, "abc123", model)
	}
	s.Task = &db.TestMockTaskStore{
		HasActiveTaskOfKindFunc: func(deviceID int, kind string) (bool, error) {
			return kind == config.TASK_KIND_PACKAGE_UPGRADE, nil
		},
	}
	return s
}

// activeRebootStore is storeWithDevice with a task store that reports an
// in-flight reboot (a generic task running TASK_COMMAND_REBOOT) for the device -
// a reboot is one of the three disruptive tasks the shared lock excludes.
func activeRebootStore() *db.DataStore {
	s := storeWithDevice(1, "abc123")
	rebootPayload, _ := json.Marshal(types.AgentTaskPayload{ID: "r", Task: tasks_mgmt.TASK_COMMAND_REBOOT})
	s.Task = &db.TestMockTaskStore{
		ListActiveTasksFunc: func(ids []int) ([]types.Task, error) {
			return []types.Task{{DeviceID: 1, Kind: config.TASK_KIND_GENERIC, PayloadJSON: string(rebootPayload)}}, nil
		},
	}
	return s
}

func TestHandleCreateGenericRejectsActivePackageUpgrade(t *testing.T) {
	store := activePackageUpgradeStore(false)
	pub := &mockPublisher{}

	body, _ := json.Marshal(types.GenericTaskRequest{Task: "uptime"})
	req := httptest.NewRequest(http.MethodPost, "/api/devices/1/tasks", bytes.NewReader(body))
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	HandleCreateGeneric(store, validator.New(), pub)(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for an in-flight package upgrade, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(pub.calls) != 0 {
		t.Errorf("nothing may be published while a package upgrade is active, got %v", pub.calls)
	}
}

func TestHandleCreateConfigRejectsActivePackageUpgrade(t *testing.T) {
	store := activePackageUpgradeStore(true)
	pub := &mockPublisher{}

	body, _ := json.Marshal(types.ConfigUpdateRequest{
		Files: map[string]string{"/etc/config/system": "config system\n"},
		Apply: []string{"/etc/init.d/system reload"},
	})
	req := httptest.NewRequest(http.MethodPost, "/api/devices/1/config", bytes.NewReader(body))
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	HandleCreateConfig(store, validator.New(), pub)(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for an in-flight package upgrade, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(pub.calls) != 0 {
		t.Errorf("nothing may be published while a package upgrade is active, got %v", pub.calls)
	}
}

func TestHandleCreateRebootRejectsActivePackageUpgrade(t *testing.T) {
	store := activePackageUpgradeStore(false)
	pub := &mockPublisher{}

	rec, req := rebootRequest("1")
	HandleCreateReboot(store, pub)(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for an in-flight package upgrade, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(pub.calls) != 0 {
		t.Errorf("nothing may be published while a package upgrade is active, got %v", pub.calls)
	}
}

func TestHandleCreateGenericRejectsActiveReboot(t *testing.T) {
	store := activeRebootStore()
	pub := &mockPublisher{}

	body, _ := json.Marshal(types.GenericTaskRequest{Task: "uptime"})
	req := httptest.NewRequest(http.MethodPost, "/api/devices/1/tasks", bytes.NewReader(body))
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	HandleCreateGeneric(store, validator.New(), pub)(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for an in-flight reboot, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(pub.calls) != 0 {
		t.Errorf("nothing may be published while a reboot is active, got %v", pub.calls)
	}
}

func TestHandleCreateRebootRejectsActiveReboot(t *testing.T) {
	store := activeRebootStore()
	pub := &mockPublisher{}

	rec, req := rebootRequest("1")
	HandleCreateReboot(store, pub)(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for a second reboot, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(pub.calls) != 0 {
		t.Errorf("nothing may be published while a reboot is active, got %v", pub.calls)
	}
}

func TestHandleCreateRebootPublishFailureIsReportedNotHidden(t *testing.T) {
	store := storeWithDevice(1, "abc123")
	var last string
	store.Task = &db.TestMockTaskStore{
		AddTaskFunc: func(taskID string, deviceID int, kind, payloadJSON, monitorType string) (types.Task, error) {
			return types.Task{TaskID: taskID, Status: "queued"}, nil
		},
		SetTaskStatusFunc: func(taskID, status string) error {
			last = status
			return nil
		},
	}
	pub := &mockPublisher{PublishFunc: func(string, string, string) error { return errStoreFailure }}

	rec, req := rebootRequest("1")
	HandleCreateReboot(store, pub)(rec, req)

	if rec.Code != http.StatusAccepted || last != config.TASK_STATUS_FAILED {
		t.Errorf("a failed publish is 202 with the task marked failed, got %d / %q", rec.Code, last)
	}
}
