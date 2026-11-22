package device

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"controller/internal/db"
	"controller/internal/types"
)

func staticIPStore() *db.DataStore {
	return &db.DataStore{
		Device: &db.TestMockDeviceStore{
			ListDevicesFunc: func() ([]types.Device, error) {
				return []types.Device{{ID: 1, Name: "a"}, {ID: 2, Name: "b"}}, nil
			},
			GetDeviceByIDFunc: func(id int) (types.Device, error) { return types.Device{ID: id, Name: "a"}, nil },
		},
		StaticIPs: &db.TestMockDeviceStaticIPStore{ListAllStaticIPsFunc: func() ([]types.DeviceStaticIP, error) {
			return []types.DeviceStaticIP{
				{DeviceID: 1, VLANUID: "", Address: "192.168.1.5/24"},
				{DeviceID: 1, VLANUID: "ab12cd", Address: "10.9.0.5/16"},
			}, nil
		}},
	}
}

func TestListAndGetCarryTheConfiguredStaticIPs(t *testing.T) {
	store := staticIPStore()

	rec := httptest.NewRecorder()
	HandleList(store)(rec, httptest.NewRequest(http.MethodGet, "/api/devices", nil))
	var list []types.Device
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list[0].StaticIPs) != 2 || list[0].StaticIPs[0] != "192.168.1.5" || list[0].StaticIPs[1] != "10.9.0.5" {
		t.Errorf("device 1: unexpected static IPs %v", list[0].StaticIPs)
	}
	if len(list[1].StaticIPs) != 0 {
		t.Errorf("device 2 has none, got %v", list[1].StaticIPs)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/devices/1", nil)
	req.SetPathValue("id", "1")
	rec = httptest.NewRecorder()
	HandleGet(store)(rec, req)
	var one types.Device
	if err := json.Unmarshal(rec.Body.Bytes(), &one); err != nil {
		t.Fatal(err)
	}
	if len(one.StaticIPs) != 2 {
		t.Errorf("the single device must carry them too, got %v", one.StaticIPs)
	}
}

func TestStaticIPFailureStillReturnsTheDevices(t *testing.T) {
	store := staticIPStore()
	store.StaticIPs = &db.TestMockDeviceStaticIPStore{ListAllStaticIPsFunc: func() ([]types.DeviceStaticIP, error) { return nil, errStoreFailure }}
	rec := httptest.NewRecorder()
	HandleList(store)(rec, httptest.NewRequest(http.MethodGet, "/api/devices", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}
