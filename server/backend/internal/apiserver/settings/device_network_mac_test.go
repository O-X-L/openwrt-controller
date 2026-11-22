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

func macStore(saved *[]types.DeviceNetworkMAC) *db.DataStore {
	return &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(id int) (types.Device, error) {
				if id != 1 {
					return types.Device{}, db.ErrNotFound
				}
				return types.Device{ID: 1}, nil
			},
		},
		NetworkMACs: &db.TestMockDeviceNetworkMACStore{
			ReplaceNetworkMACsFunc: func(deviceID int, macs []types.DeviceNetworkMAC) ([]types.DeviceNetworkMAC, error) {
				*saved = macs
				return macs, nil
			},
		},
	}
}

func putMACs(store *db.DataStore, id, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPut, "/api/devices/"+id+"/settings/network_macs", bytes.NewBufferString(body))
	req.SetPathValue("id", id)
	rec := httptest.NewRecorder()
	HandleDeviceNetworkMACsPut(store)(rec, req)
	return rec
}

func TestHandleDeviceNetworkMACsPutSavesAndNormalizes(t *testing.T) {
	var saved []types.DeviceNetworkMAC
	rec := putMACs(macStore(&saved), "1",
		`{"macs":[{"vlan_uid":"untagged","mac":"2C:C8:1B:AC:3F:C2"},{"vlan_uid":"a1b2c3","mac":"02:00:00:00:00:01"}]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(saved) != 2 || saved[0].VLANUID != "untagged" || saved[0].MAC != "2c:c8:1b:ac:3f:c2" || saved[1].VLANUID != "a1b2c3" {
		t.Errorf("unexpected saved (MAC must be lowercased) %+v", saved)
	}
}

func TestHandleDeviceNetworkMACsPutRejectsBadValues(t *testing.T) {
	for name, body := range map[string]string{
		"not a mac":     `{"macs":[{"vlan_uid":"untagged","mac":"not-a-mac"}]}`,
		"no colons":     `{"macs":[{"vlan_uid":"untagged","mac":"2cc81bac3fc2"}]}`,
		"short":         `{"macs":[{"vlan_uid":"untagged","mac":"2c:c8:1b:ac:3f"}]}`,
		"non-hex octet": `{"macs":[{"vlan_uid":"untagged","mac":"2c:zz:1b:ac:3f:c2"}]}`,
		"injection":     `{"macs":[{"vlan_uid":"untagged","mac":"2c:c8:1b:ac:3f:c2' reboot '"}]}`,
		"non-hex uid":   `{"macs":[{"vlan_uid":"guest","mac":"2c:c8:1b:ac:3f:c2"}]}`,
		"empty uid":     `{"macs":[{"vlan_uid":"","mac":"2c:c8:1b:ac:3f:c2"}]}`,
		"duplicate uid": `{"macs":[{"vlan_uid":"untagged","mac":"2c:c8:1b:ac:3f:c2"},{"vlan_uid":"untagged","mac":"2c:c8:1b:ac:3f:c3"}]}`,
		"missing mac":   `{"macs":[{"vlan_uid":"untagged"}]}`,
		"bad json":      `{`,
	} {
		t.Run(name, func(t *testing.T) {
			var saved []types.DeviceNetworkMAC
			if rec := putMACs(macStore(&saved), "1", body); rec.Code != http.StatusBadRequest {
				t.Errorf("expected 400, got %d: %s", rec.Code, rec.Body.String())
			}
			if saved != nil {
				t.Errorf("nothing should be saved")
			}
		})
	}
}

func TestHandleDeviceNetworkMACsPutUnknownDevice(t *testing.T) {
	var saved []types.DeviceNetworkMAC
	if rec := putMACs(macStore(&saved), "2", `{"macs":[]}`); rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleDeviceNetworkMACsGet(t *testing.T) {
	store := macStore(new([]types.DeviceNetworkMAC))
	store.NetworkMACs = &db.TestMockDeviceNetworkMACStore{
		ListNetworkMACsFunc: func(int) ([]types.DeviceNetworkMAC, error) {
			return []types.DeviceNetworkMAC{{VLANUID: "untagged", MAC: "2c:c8:1b:ac:3f:c2"}}, nil
		},
	}
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	HandleDeviceNetworkMACsGet(store)(rec, req)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("2c:c8:1b:ac:3f:c2")) {
		t.Fatalf("unexpected response %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleDeviceNetworkMACsStoreFailuresAre500(t *testing.T) {
	failing := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(id int) (types.Device, error) { return types.Device{ID: id}, nil },
		},
		NetworkMACs: &db.TestMockDeviceNetworkMACStore{
			ListNetworkMACsFunc: func(int) ([]types.DeviceNetworkMAC, error) { return nil, errors.New("boom") },
			ReplaceNetworkMACsFunc: func(int, []types.DeviceNetworkMAC) ([]types.DeviceNetworkMAC, error) {
				return nil, errors.New("boom")
			},
		},
	}

	get := httptest.NewRequest(http.MethodGet, "/x", nil)
	get.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	HandleDeviceNetworkMACsGet(failing)(rec, get)
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("GET: expected 500, got %d", rec.Code)
	}

	if rec := putMACs(failing, "1", `{"macs":[{"vlan_uid":"untagged","mac":"2c:c8:1b:ac:3f:c2"}]}`); rec.Code != http.StatusInternalServerError {
		t.Errorf("PUT: expected 500, got %d", rec.Code)
	}
}
