package group

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"controller/internal/db"
	"controller/internal/types"
)

func TestHandleListReturnsGroups(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{
		ListGroupsFunc: func() ([]types.Group, error) {
			return []types.Group{{ID: 1, PrettyName: "Global"}, {ID: 2, PrettyName: "Default"}}, nil
		},
	}}

	req := httptest.NewRequest(http.MethodGet, "/api/groups", nil)
	rec := httptest.NewRecorder()
	HandleList(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	var groups []types.Group
	if err := json.Unmarshal(rec.Body.Bytes(), &groups); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if len(groups) != 2 {
		t.Fatalf("expected 2 groups, got %d", len(groups))
	}
}

func TestHandleListStoreErrorReturns500(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{
		ListGroupsFunc: func() ([]types.Group, error) { return nil, errStoreFailure },
	}}

	req := httptest.NewRequest(http.MethodGet, "/api/groups", nil)
	rec := httptest.NewRecorder()
	HandleList(store)(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
}

func TestHandleListMarksGroupsWithOverrides(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			ListGroupsFunc: func() ([]types.Group, error) {
				return []types.Group{{ID: 1, PrettyName: "Global"}, {ID: 2, PrettyName: "Office"}, {ID: 3, PrettyName: "Warehouse"}}, nil
			},
		},
		GeneralSettings: &db.TestMockGeneralSettingsStore{
			GetGeneralSettingsByGroupFunc: func(groupID int) (types.GeneralSettings, error) {
				if groupID == 1 {
					return types.GeneralSettings{GroupID: 1}, nil
				}
				return types.GeneralSettings{}, db.ErrNotFound
			},
		},
		NetworkSettings: &db.TestMockDeviceNetworkSettingsStore{
			GetNetworkSettingsByGroupFunc: func(groupID int) (types.DeviceNetworkSettings, error) {
				if groupID == 2 {
					return types.DeviceNetworkSettings{GroupID: 2}, nil
				}
				return types.DeviceNetworkSettings{}, db.ErrNotFound
			},
		},
		SystemSettings: &db.TestMockDeviceSystemSettingsStore{
			GetSystemSettingsByGroupFunc: func(int) (types.DeviceSystemSettings, error) {
				return types.DeviceSystemSettings{}, db.ErrNotFound
			},
		},
		WirelessSettings: &db.TestMockDeviceWirelessSettingsStore{
			GetWirelessSettingsByGroupFunc: func(int) (types.DeviceWirelessSettings, error) {
				return types.DeviceWirelessSettings{}, db.ErrNotFound
			},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/groups", nil)
	rec := httptest.NewRecorder()
	HandleList(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var groups []types.Group
	if err := json.Unmarshal(rec.Body.Bytes(), &groups); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if len(groups) != 3 {
		t.Fatalf("expected 3 groups, got %d", len(groups))
	}
	if got := groups[0].Overrides; len(got) != 1 || got[0] != "general" {
		t.Errorf("expected group 1 to override [general], got %v", got)
	}
	if got := groups[1].Overrides; len(got) != 1 || got[0] != "network" {
		t.Errorf("expected group 2 to override [network], got %v", got)
	}
	if got := groups[2].Overrides; len(got) != 0 {
		t.Errorf("expected group 3 to have no overrides, got %v", got)
	}
}
