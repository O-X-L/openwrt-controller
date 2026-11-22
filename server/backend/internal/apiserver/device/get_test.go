package device

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"controller/internal/db"
	"controller/internal/types"
)

func TestHandleGetFound(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		GetDeviceByIDFunc: func(id int) (types.Device, error) {
			if id != 7 {
				t.Errorf("unexpected id passed to store: %d", id)
			}
			return types.Device{ID: 7, Name: "router-7"}, nil
		},
	}}

	req := httptest.NewRequest(http.MethodGet, "/api/devices/7", nil)
	req.SetPathValue("id", "7")
	rec := httptest.NewRecorder()
	HandleGet(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var e types.Device
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if e.ID != 7 || e.Name != "router-7" {
		t.Errorf("unexpected device: %+v", e)
	}
}

func TestHandleGetNotFound(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		GetDeviceByIDFunc: func(id int) (types.Device, error) { return types.Device{}, db.ErrNotFound },
	}}

	req := httptest.NewRequest(http.MethodGet, "/api/devices/99", nil)
	req.SetPathValue("id", "99")
	rec := httptest.NewRecorder()
	HandleGet(store)(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleGetInvalidID(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{}}

	req := httptest.NewRequest(http.MethodGet, "/api/devices/abc", nil)
	req.SetPathValue("id", "abc")
	rec := httptest.NewRecorder()
	HandleGet(store)(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleGetIncludesConfigStatus(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		GetDeviceByIDFunc: func(id int) (types.Device, error) { return types.Device{ID: id, Name: "r"}, nil },
	}}
	req := httptest.NewRequest(http.MethodGet, "/api/devices/1", nil)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	HandleGet(store)(rec, req)

	var d types.Device
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if d.ConfigStatus != "unmanaged" {
		t.Errorf("expected config_status unmanaged, got %q", d.ConfigStatus)
	}
}
