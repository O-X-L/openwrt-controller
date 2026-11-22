package settings

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"controller/internal/db"
	"controller/internal/types"
)

func staticIPStore(saved *[]types.DeviceStaticIP) *db.DataStore {
	return &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(id int) (types.Device, error) {
				if id != 1 {
					return types.Device{}, db.ErrNotFound
				}
				return types.Device{ID: 1}, nil
			},
		},
		StaticIPs: &db.TestMockDeviceStaticIPStore{
			ReplaceStaticIPsFunc: func(deviceID int, ips []types.DeviceStaticIP) ([]types.DeviceStaticIP, error) {
				*saved = ips
				return ips, nil
			},
		},
	}
}

func putStaticIPs(store *db.DataStore, id, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPut, "/api/devices/"+id+"/settings/network_static_ips", bytes.NewBufferString(body))
	req.SetPathValue("id", id)
	rec := httptest.NewRecorder()
	HandleDeviceStaticIPsPut(store)(rec, req)
	return rec
}

func TestHandleDeviceStaticIPsPutSaves(t *testing.T) {
	var saved []types.DeviceStaticIP
	rec := putStaticIPs(staticIPStore(&saved), "1",
		`{"static_ips":[{"vlan_uid":"untagged","address":"192.168.1.5/24","gateway":"192.168.1.1","dns":["1.1.1.1"]},{"vlan_uid":"a1b2c3","address":"10.0.10.5/24"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(saved) != 2 || saved[0].Address != "192.168.1.5/24" || saved[0].Gateway != "192.168.1.1" || saved[1].VLANUID != "a1b2c3" {
		t.Errorf("unexpected saved %+v", saved)
	}
}

func TestHandleDeviceStaticIPsPutRejectsBadValues(t *testing.T) {
	for name, body := range map[string]string{
		"no prefix":     `{"static_ips":[{"vlan_uid":"untagged","address":"192.168.1.5"}]}`,
		"ipv6":          `{"static_ips":[{"vlan_uid":"untagged","address":"fd00::5/64"}]}`,
		"injection":     `{"static_ips":[{"vlan_uid":"untagged","address":"1.2.3.4/24' reboot '"}]}`,
		"bad gateway":   `{"static_ips":[{"vlan_uid":"untagged","address":"1.2.3.4/24","gateway":"x"}]}`,
		"bad dns":       `{"static_ips":[{"vlan_uid":"untagged","address":"1.2.3.4/24","dns":["nope"]}]}`,
		"non-hex uid":   `{"static_ips":[{"vlan_uid":"guest","address":"1.2.3.4/24"}]}`,
		"empty uid":     `{"static_ips":[{"vlan_uid":"","address":"1.2.3.4/24"}]}`,
		"old vid field": `{"static_ips":[{"vid":10,"address":"1.2.3.4/24"}]}`,
		"duplicate uid": `{"static_ips":[{"vlan_uid":"untagged","address":"1.2.3.4/24"},{"vlan_uid":"untagged","address":"1.2.3.5/24"}]}`,
		"bad json":      `{`,
	} {
		t.Run(name, func(t *testing.T) {
			var saved []types.DeviceStaticIP
			if rec := putStaticIPs(staticIPStore(&saved), "1", body); rec.Code != http.StatusBadRequest {
				t.Errorf("expected 400, got %d", rec.Code)
			}
			if saved != nil {
				t.Errorf("nothing should be saved")
			}
		})
	}
}

func TestHandleDeviceStaticIPsPutUnknownDevice(t *testing.T) {
	var saved []types.DeviceStaticIP
	if rec := putStaticIPs(staticIPStore(&saved), "2", `{"static_ips":[]}`); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleDeviceStaticIPsGet(t *testing.T) {
	store := staticIPStore(new([]types.DeviceStaticIP))
	store.StaticIPs = &db.TestMockDeviceStaticIPStore{
		ListStaticIPsFunc: func(int) ([]types.DeviceStaticIP, error) {
			return []types.DeviceStaticIP{{VLANUID: "untagged", Address: "192.168.1.5/24"}}, nil
		},
	}
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	HandleDeviceStaticIPsGet(store)(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("192.168.1.5/24")) {
		t.Fatalf("unexpected response %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleDeviceStaticIPsGetUnknownDevice(t *testing.T) {
	store := staticIPStore(new([]types.DeviceStaticIP))
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.SetPathValue("id", "2")
	rec := httptest.NewRecorder()
	HandleDeviceStaticIPsGet(store)(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleDeviceStaticIPsGetInvalidID(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.SetPathValue("id", "abc")
	rec := httptest.NewRecorder()
	HandleDeviceStaticIPsGet(staticIPStore(new([]types.DeviceStaticIP)))(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleDeviceStaticIPsStoreFailuresAre500(t *testing.T) {
	failing := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(id int) (types.Device, error) { return types.Device{ID: id}, nil },
		},
		StaticIPs: &db.TestMockDeviceStaticIPStore{
			ListStaticIPsFunc: func(int) ([]types.DeviceStaticIP, error) { return nil, errors.New("boom") },
			ReplaceStaticIPsFunc: func(int, []types.DeviceStaticIP) ([]types.DeviceStaticIP, error) {
				return nil, errors.New("boom")
			},
		},
	}

	get := httptest.NewRequest(http.MethodGet, "/x", nil)
	get.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	HandleDeviceStaticIPsGet(failing)(rec, get)
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("GET: expected 500, got %d", rec.Code)
	}

	if rec := putStaticIPs(failing, "1", `{"static_ips":[{"vlan_uid":"untagged","address":"1.2.3.4/24"}]}`); rec.Code != http.StatusInternalServerError {
		t.Errorf("PUT: expected 500, got %d", rec.Code)
	}

	deviceLookupFails := &db.DataStore{Device: &db.TestMockDeviceStore{
		GetDeviceByIDFunc: func(int) (types.Device, error) { return types.Device{}, errors.New("boom") },
	}}
	if rec := putStaticIPs(deviceLookupFails, "1", `{"static_ips":[]}`); rec.Code != http.StatusInternalServerError {
		t.Errorf("PUT with a failing device lookup: expected 500, got %d", rec.Code)
	}
}

func TestHandleDeviceStaticIPsPutEmptyListClears(t *testing.T) {
	var saved []types.DeviceStaticIP
	rec := putStaticIPs(staticIPStore(&saved), "1", `{"static_ips":[]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if saved == nil || len(saved) != 0 {
		t.Errorf("an empty list must replace (clear) the device's static IPs, got %#v", saved)
	}
}
