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

func TestHandleDeviceNetworkGetSynthesizesAllNilWhenNoOverridesExist(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
		},
		NetworkSettings: &db.TestMockDeviceNetworkSettingsStore{
			GetNetworkSettingsByGroupFunc: func(groupID int) (types.DeviceNetworkSettings, error) {
				return types.DeviceNetworkSettings{}, db.ErrNotFound
			},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/groups/3/settings/device_network", nil)
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceNetworkGet(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var ns types.DeviceNetworkSettings
	if err := json.Unmarshal(rec.Body.Bytes(), &ns); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if ns.GroupID != 3 || ns.VLANs != nil {
		t.Errorf("expected an all-nil synthesized object, got %+v", ns)
	}
}

func TestHandleDeviceNetworkGetUnknownGroupReturns404(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{}, db.ErrNotFound },
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/groups/99/settings/device_network", nil)
	req.SetPathValue("id", "99")
	rec := httptest.NewRecorder()
	HandleDeviceNetworkGet(store)(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleDeviceNetworkPutSuccess(t *testing.T) {
	var gotVLANs []types.DeviceVLANSettings
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
		},
		NetworkSettings: &db.TestMockDeviceNetworkSettingsStore{
			UpsertNetworkSettingsFunc: func(groupID int, vlans []types.DeviceVLANSettings, untaggedDHCP *bool) (types.DeviceNetworkSettings, error) {
				gotVLANs = vlans
				return types.DeviceNetworkSettings{GroupID: groupID, VLANs: vlans}, nil
			},
		},
	}

	body, _ := json.Marshal(NetworkPutRequest{VLANs: []VLANRequest{{UID: "a", VID: 10}}})
	req := httptest.NewRequest(http.MethodPut, "/api/groups/3/settings/device_network", bytes.NewReader(body))
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceNetworkPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(gotVLANs) != 1 || gotVLANs[0].VID != 10 {
		t.Errorf("expected UpsertNetworkSettings called with 1 VLAN (VID=10), got %+v", gotVLANs)
	}
}

func TestHandleDeviceNetworkPutRejectsInvalidVID(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{}}

	body, _ := json.Marshal(NetworkPutRequest{VLANs: []VLANRequest{{UID: "a", VID: 5000}}})
	req := httptest.NewRequest(http.MethodPut, "/api/groups/3/settings/device_network", bytes.NewReader(body))
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceNetworkPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleDeviceNetworkPutRejectsReservedVID1(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{}}

	// VID 1 is reserved for the native/untagged VLAN the network config
	// template hardcodes on swconfig-style hardware - see VLANRequest.VID's
	// doc comment.
	body, _ := json.Marshal(NetworkPutRequest{VLANs: []VLANRequest{{UID: "a", VID: 1}}})
	req := httptest.NewRequest(http.MethodPut, "/api/groups/3/settings/device_network", bytes.NewReader(body))
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceNetworkPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleDeviceNetworkPutRejectsNonHexUID(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{}}

	// UID gets spliced directly into a UCI section name - a hyphen (or
	// anything else outside 0-9a-f) produces a config the real `uci`
	// parser rejects (see VLANRequest.UID's doc comment).
	body, _ := json.Marshal(NetworkPutRequest{VLANs: []VLANRequest{{UID: "guest-vlan", VID: 10}}})
	req := httptest.NewRequest(http.MethodPut, "/api/groups/3/settings/device_network", bytes.NewReader(body))
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceNetworkPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleDeviceNetworkPutUnknownGroupReturns404(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{}, db.ErrNotFound },
		},
	}

	body, _ := json.Marshal(NetworkPutRequest{VLANs: []VLANRequest{{UID: "a", VID: 10}}})
	req := httptest.NewRequest(http.MethodPut, "/api/groups/99/settings/device_network", bytes.NewReader(body))
	req.SetPathValue("id", "99")
	rec := httptest.NewRecorder()
	HandleDeviceNetworkPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleDeviceNetworkDeleteSuccess(t *testing.T) {
	deleted := -1
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
		},
		NetworkSettings: &db.TestMockDeviceNetworkSettingsStore{
			DeleteNetworkSettingsFunc: func(groupID int) error { deleted = groupID; return nil },
		},
	}

	req := httptest.NewRequest(http.MethodDelete, "/api/groups/3/settings/device_network", nil)
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDeviceNetworkDelete(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if deleted != 3 {
		t.Errorf("expected DeleteNetworkSettings called with 3, got %d", deleted)
	}
}

func TestHandleDeviceNetworkPutInvalidID(t *testing.T) {
	store := &db.DataStore{}

	body, _ := json.Marshal(NetworkPutRequest{})
	req := httptest.NewRequest(http.MethodPut, "/api/groups/abc/settings/device_network", bytes.NewReader(body))
	req.SetPathValue("id", "abc")
	rec := httptest.NewRecorder()
	HandleDeviceNetworkPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}
