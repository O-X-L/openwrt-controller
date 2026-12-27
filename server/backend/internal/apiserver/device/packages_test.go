package device

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"controller/internal/db"
	"controller/internal/types"
)

func TestHandleListPackages(t *testing.T) {
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(id int) (types.Device, error) {
				if id != 7 {
					return types.Device{}, db.ErrNotFound
				}
				return types.Device{ID: 7}, nil
			},
		},
		Packages: &db.TestMockDevicePackageStore{
			ListDevicePackagesFunc: func(deviceID int) ([]types.DevicePackage, error) {
				return []types.DevicePackage{{Name: "controller-agent", Version: "1.3.6-r1"}}, nil
			},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/devices/7/packages", nil)
	req.SetPathValue("id", "7")
	rec := httptest.NewRecorder()
	HandleListPackages(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Packages []types.DevicePackage `json:"packages"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if len(resp.Packages) != 1 || resp.Packages[0].Name != "controller-agent" {
		t.Errorf("expected the recorded packages, got %+v", resp.Packages)
	}
}

func TestHandleListPackagesEmptyForUnreportedDevice(t *testing.T) {
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(int) (types.Device, error) { return types.Device{ID: 7}, nil },
		},
		Packages: &db.TestMockDevicePackageStore{},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/devices/7/packages", nil)
	req.SetPathValue("id", "7")
	rec := httptest.NewRecorder()
	HandleListPackages(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var resp struct {
		Packages []types.DevicePackage `json:"packages"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Packages == nil || len(resp.Packages) != 0 {
		t.Errorf("expected an empty package list, got %+v", resp.Packages)
	}
}

func TestHandleListPackagesUnknownDeviceReturns404(t *testing.T) {
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(int) (types.Device, error) { return types.Device{}, db.ErrNotFound },
		},
		Packages: &db.TestMockDevicePackageStore{},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/devices/99/packages", nil)
	req.SetPathValue("id", "99")
	rec := httptest.NewRecorder()
	HandleListPackages(store)(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}
