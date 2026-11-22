package settings

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-playground/validator/v10"

	"controller/internal/db"
	"controller/internal/types"
)

func TestHandleDeviceSystemGetSynthesizesAllNilWhenNoOverridesExist(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
		},
		SystemSettings: &db.TestMockDeviceSystemSettingsStore{
			GetSystemSettingsByGroupFunc: func(groupID int) (types.DeviceSystemSettings, error) {
				return types.DeviceSystemSettings{}, db.ErrNotFound
			},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/groups/3/settings/device_system", nil)
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceSystemGet(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var ss types.DeviceSystemSettings
	if err := json.Unmarshal(rec.Body.Bytes(), &ss); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if ss.GroupID != 3 || ss.Timezone != nil {
		t.Errorf("expected an all-nil synthesized object, got %+v", ss)
	}
}

func TestHandleDeviceSystemPutSuccess(t *testing.T) {
	var gotFields types.DeviceSystemSettings
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
		},
		SystemSettings: &db.TestMockDeviceSystemSettingsStore{
			UpsertSystemSettingsFunc: func(groupID int, fields types.DeviceSystemSettings) (types.DeviceSystemSettings, error) {
				gotFields = fields
				fields.GroupID = groupID
				return fields, nil
			},
		},
	}

	tz := "Europe/Vienna"
	body, _ := json.Marshal(SystemPutRequest{Timezone: &tz})
	req := httptest.NewRequest(http.MethodPut, "/api/groups/3/settings/device_system", bytes.NewReader(body))
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceSystemPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if gotFields.Timezone == nil || *gotFields.Timezone != "Europe/Vienna" {
		t.Errorf("expected UpsertSystemSettings called with Timezone=Europe/Vienna, got %+v", gotFields)
	}
}

func TestHandleDeviceSystemPutRejectsInvalidSyslogProtocol(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{}}

	proto := "icmp"
	body, _ := json.Marshal(SystemPutRequest{SyslogProtocol: &proto})
	req := httptest.NewRequest(http.MethodPut, "/api/groups/3/settings/device_system", bytes.NewReader(body))
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceSystemPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleDeviceSystemPutUnknownGroupReturns404(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{}, db.ErrNotFound },
		},
	}

	body, _ := json.Marshal(SystemPutRequest{})
	req := httptest.NewRequest(http.MethodPut, "/api/groups/99/settings/device_system", bytes.NewReader(body))
	req.SetPathValue("id", "99")
	rec := httptest.NewRecorder()
	HandleDeviceSystemPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleDeviceSystemDeleteSuccess(t *testing.T) {
	deleted := -1
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
		},
		SystemSettings: &db.TestMockDeviceSystemSettingsStore{
			DeleteSystemSettingsFunc: func(groupID int) error { deleted = groupID; return nil },
		},
	}

	req := httptest.NewRequest(http.MethodDelete, "/api/groups/3/settings/device_system", nil)
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceSystemDelete(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if deleted != 3 {
		t.Errorf("expected DeleteSystemSettings called with 3, got %d", deleted)
	}
}

func TestHandleDeviceSystemPutInvalidID(t *testing.T) {
	store := &db.DataStore{}

	body, _ := json.Marshal(SystemPutRequest{})
	req := httptest.NewRequest(http.MethodPut, "/api/groups/abc/settings/device_system", bytes.NewReader(body))
	req.SetPathValue("id", "abc")
	rec := httptest.NewRecorder()
	HandleDeviceSystemPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func systemPut(t *testing.T, mutate func(*SystemPutRequest)) *httptest.ResponseRecorder {
	t.Helper()
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id}, nil }},
		SystemSettings: &db.TestMockDeviceSystemSettingsStore{
			UpsertSystemSettingsFunc: func(groupID int, f types.DeviceSystemSettings) (types.DeviceSystemSettings, error) {
				return f, nil
			},
		},
	}
	var reqBody SystemPutRequest
	mutate(&reqBody)
	body, _ := json.Marshal(reqBody)
	req := httptest.NewRequest(http.MethodPut, "/api/groups/3/settings/device_system", bytes.NewReader(body))
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceSystemPut(store, validator.New())(rec, req)
	return rec
}

func TestHandleDeviceSystemPutTextValidation(t *testing.T) {
	str := func(s string) *string { return &s }
	for name, tc := range map[string]struct {
		mutate func(*SystemPutRequest)
		want   int
	}{
		"ip as syslog server":        {func(r *SystemPutRequest) { r.SyslogServerIP = str("10.0.0.5") }, http.StatusOK},
		"hostname as syslog server":  {func(r *SystemPutRequest) { r.SyslogServerIP = str("logs.example.com") }, http.StatusOK},
		"garbage as syslog server":   {func(r *SystemPutRequest) { r.SyslogServerIP = str("not a host!") }, http.StatusBadRequest},
		"quote in the syslog server": {func(r *SystemPutRequest) { r.SyslogServerIP = str("a'b") }, http.StatusBadRequest},
		"line break in the prefix":   {func(r *SystemPutRequest) { r.SyslogPrefix = str("a\nb") }, http.StatusBadRequest},
		"line break in the timezone": {func(r *SystemPutRequest) { r.Timezone = str("CET-1\n") }, http.StatusBadRequest},
		"apostrophe in the prefix":   {func(r *SystemPutRequest) { r.SyslogPrefix = str("ap's") }, http.StatusOK},
	} {
		if rec := systemPut(t, tc.mutate); rec.Code != tc.want {
			t.Errorf("%s: expected %d, got %d", name, tc.want, rec.Code)
		}
	}
}
