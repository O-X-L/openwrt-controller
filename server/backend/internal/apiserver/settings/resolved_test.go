package settings

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"controller/internal/db"
	"controller/internal/types"
)

func newResolvedRequest(kind, target, id string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/api/settings/"+kind+"/"+target+"/"+id, nil)
	req.SetPathValue("kind", kind)
	req.SetPathValue("target", target)
	req.SetPathValue("id", id)
	return req
}

func TestHandleGetResolvedForGroup(t *testing.T) {
	store := &db.DataStore{
		GeneralSettings: &db.TestMockGeneralSettingsStore{
			ResolveEffectiveSettingsFunc: func(groupID int) (types.EffectiveGeneralSettings, error) {
				if groupID != 22 {
					t.Errorf("unexpected group id: %d", groupID)
				}
				return types.EffectiveGeneralSettings{MonitorIntervalSeconds: 60, StatsRetentionHours: 1440}, nil
			},
		},
	}

	rec := httptest.NewRecorder()
	HandleGetResolved(store)(rec, newResolvedRequest("general", "group", "22"))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var effective types.EffectiveGeneralSettings
	if err := json.Unmarshal(rec.Body.Bytes(), &effective); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if effective.MonitorIntervalSeconds != 60 || effective.StatsRetentionHours != 1440 {
		t.Errorf("unexpected effective settings: %+v", effective)
	}
}

func TestHandleGetResolvedForDevice(t *testing.T) {
	store := &db.DataStore{
		GeneralSettings: &db.TestMockGeneralSettingsStore{
			ResolveEffectiveSettingsForDeviceFunc: func(deviceID int) (types.EffectiveGeneralSettings, error) {
				if deviceID != 7 {
					t.Errorf("unexpected device id: %d", deviceID)
				}
				return types.EffectiveGeneralSettings{MonitorIntervalSeconds: 30, StatsRetentionHours: 24}, nil
			},
		},
	}

	rec := httptest.NewRecorder()
	HandleGetResolved(store)(rec, newResolvedRequest("general", "device", "7"))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var effective types.EffectiveGeneralSettings
	if err := json.Unmarshal(rec.Body.Bytes(), &effective); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if effective.MonitorIntervalSeconds != 30 {
		t.Errorf("unexpected effective settings: %+v", effective)
	}
}

func TestHandleGetResolvedUnknownKind(t *testing.T) {
	store := &db.DataStore{}

	rec := httptest.NewRecorder()
	HandleGetResolved(store)(rec, newResolvedRequest("bogus", "group", "22"))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleGetResolvedUnknownTarget(t *testing.T) {
	store := &db.DataStore{}

	rec := httptest.NewRecorder()
	HandleGetResolved(store)(rec, newResolvedRequest("general", "site", "22"))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleGetResolvedGroupNotFound(t *testing.T) {
	store := &db.DataStore{
		GeneralSettings: &db.TestMockGeneralSettingsStore{
			ResolveEffectiveSettingsFunc: func(groupID int) (types.EffectiveGeneralSettings, error) {
				return types.EffectiveGeneralSettings{}, db.ErrNotFound
			},
		},
	}

	rec := httptest.NewRecorder()
	HandleGetResolved(store)(rec, newResolvedRequest("general", "group", "99"))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleGetResolvedDeviceNotFound(t *testing.T) {
	store := &db.DataStore{
		GeneralSettings: &db.TestMockGeneralSettingsStore{
			ResolveEffectiveSettingsForDeviceFunc: func(deviceID int) (types.EffectiveGeneralSettings, error) {
				return types.EffectiveGeneralSettings{}, db.ErrNotFound
			},
		},
	}

	rec := httptest.NewRecorder()
	HandleGetResolved(store)(rec, newResolvedRequest("general", "device", "99"))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleGetResolvedInvalidID(t *testing.T) {
	store := &db.DataStore{}

	rec := httptest.NewRecorder()
	HandleGetResolved(store)(rec, newResolvedRequest("general", "group", "abc"))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleGetResolvedNetworkForGroup(t *testing.T) {
	store := &db.DataStore{
		NetworkSettings: &db.TestMockDeviceNetworkSettingsStore{
			ResolveEffectiveNetworkSettingsFunc: func(groupID int) (types.EffectiveDeviceNetworkSettings, error) {
				if groupID != 22 {
					t.Errorf("unexpected group id: %d", groupID)
				}
				return types.EffectiveDeviceNetworkSettings{VLANs: []types.DeviceVLANSettings{{UID: "a", VID: 10}}}, nil
			},
		},
	}

	rec := httptest.NewRecorder()
	HandleGetResolved(store)(rec, newResolvedRequest("network", "group", "22"))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var effective types.EffectiveDeviceNetworkSettings
	if err := json.Unmarshal(rec.Body.Bytes(), &effective); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if len(effective.VLANs) != 1 || effective.VLANs[0].VID != 10 {
		t.Errorf("unexpected effective settings: %+v", effective)
	}
}

func TestHandleGetResolvedNetworkForDevice(t *testing.T) {
	store := &db.DataStore{
		NetworkSettings: &db.TestMockDeviceNetworkSettingsStore{
			ResolveEffectiveNetworkSettingsForDeviceFunc: func(deviceID int) (types.EffectiveDeviceNetworkSettings, error) {
				if deviceID != 7 {
					t.Errorf("unexpected device id: %d", deviceID)
				}
				return types.EffectiveDeviceNetworkSettings{VLANs: []types.DeviceVLANSettings{}}, nil
			},
		},
	}

	rec := httptest.NewRecorder()
	HandleGetResolved(store)(rec, newResolvedRequest("network", "device", "7"))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleGetResolvedSystemForGroup(t *testing.T) {
	store := &db.DataStore{
		SystemSettings: &db.TestMockDeviceSystemSettingsStore{
			ResolveEffectiveSystemSettingsFunc: func(groupID int) (types.EffectiveDeviceSystemSettings, error) {
				if groupID != 22 {
					t.Errorf("unexpected group id: %d", groupID)
				}
				return types.EffectiveDeviceSystemSettings{Timezone: "UTC", LogLevelKernel: 8}, nil
			},
		},
	}

	rec := httptest.NewRecorder()
	HandleGetResolved(store)(rec, newResolvedRequest("system", "group", "22"))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var effective types.EffectiveDeviceSystemSettings
	if err := json.Unmarshal(rec.Body.Bytes(), &effective); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if effective.Timezone != "UTC" {
		t.Errorf("unexpected effective settings: %+v", effective)
	}
}

func TestHandleGetResolvedWirelessForGroup(t *testing.T) {
	store := &db.DataStore{
		WirelessSettings: &db.TestMockDeviceWirelessSettingsStore{
			ResolveEffectiveWirelessSettingsFunc: func(groupID int) (types.EffectiveDeviceWirelessSettings, error) {
				if groupID != 22 {
					t.Errorf("unexpected group id: %d", groupID)
				}
				return types.EffectiveDeviceWirelessSettings{CountryCode: "DE"}, nil
			},
		},
	}

	rec := httptest.NewRecorder()
	HandleGetResolved(store)(rec, newResolvedRequest("wireless", "group", "22"))

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var effective types.EffectiveDeviceWirelessSettings
	if err := json.Unmarshal(rec.Body.Bytes(), &effective); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if effective.CountryCode != "DE" {
		t.Errorf("unexpected effective settings: %+v", effective)
	}
}
