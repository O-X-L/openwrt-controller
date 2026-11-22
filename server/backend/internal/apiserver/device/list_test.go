package device

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"controller/internal/db"
	"controller/internal/types"
)

func TestHandleListReturnsDevices(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		ListDevicesFunc: func() ([]types.Device, error) {
			return []types.Device{{ID: 1, Name: "router-1"}, {ID: 2, Name: "router-2"}}, nil
		},
	}}

	req := httptest.NewRequest(http.MethodGet, "/api/devices", nil)
	rec := httptest.NewRecorder()
	HandleList(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	var devices []types.Device
	if err := json.Unmarshal(rec.Body.Bytes(), &devices); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if len(devices) != 2 {
		t.Fatalf("expected 2 devices, got %d", len(devices))
	}
}

func TestHandleListStoreErrorReturns500(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		ListDevicesFunc: func() ([]types.Device, error) { return nil, errStoreFailure },
	}}

	req := httptest.NewRequest(http.MethodGet, "/api/devices", nil)
	rec := httptest.NewRecorder()
	HandleList(store)(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
}

func TestHandleListIncludesConfigStatus(t *testing.T) {
	model := "OWRT-Controller Test AP (DSA, 1 NIC)"
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		ListDevicesFunc: func() ([]types.Device, error) {
			return []types.Device{{ID: 1, Name: "unmanaged"}, {ID: 2, Name: "fresh", Model: &model}}, nil
		},
	},
		NetworkSettings:  &db.TestMockDeviceNetworkSettingsStore{},
		WirelessSettings: &db.TestMockDeviceWirelessSettingsStore{},
	}

	rec := httptest.NewRecorder()
	HandleList(store)(rec, httptest.NewRequest(http.MethodGet, "/api/devices", nil))

	var devices []types.Device
	if err := json.Unmarshal(rec.Body.Bytes(), &devices); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if devices[0].ConfigStatus != "unmanaged" || devices[1].ConfigStatus != "unknown" {
		t.Errorf("unexpected config statuses: %q, %q", devices[0].ConfigStatus, devices[1].ConfigStatus)
	}
}
