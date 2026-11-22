package db

import (
	"reflect"
	"testing"

	"controller/internal/types"
)

func TestGetWirelessSettingsByGroupNotFound(t *testing.T) {
	store, groupStore := newTestWirelessSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	if _, err := store.GetWirelessSettingsByGroup(def.ID); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestUpsertWirelessSettingsCreatesRowAndWIFIs(t *testing.T) {
	store, groupStore := newTestWirelessSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	ws, err := store.UpsertWirelessSettings(def.ID, types.DeviceWirelessSettings{
		CountryCode: strPtr("DE"),
		WIFIs:       []types.DeviceWirelessWIFISettings{{UID: "a", SSID: "office"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ws.CountryCode == nil || *ws.CountryCode != "DE" {
		t.Errorf("unexpected settings: %+v", ws)
	}
	if len(ws.WIFIs) != 1 || ws.WIFIs[0].SSID != "office" {
		t.Fatalf("expected 1 WIFI, got %+v", ws.WIFIs)
	}

	got, err := store.GetWirelessSettingsByGroup(def.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got.WIFIs) != 1 {
		t.Errorf("expected 1 persisted WIFI, got %+v", got.WIFIs)
	}
}

func TestUpsertWirelessSettingsIsFullReplace(t *testing.T) {
	store, groupStore := newTestWirelessSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	if _, err := store.UpsertWirelessSettings(def.ID, types.DeviceWirelessSettings{
		CountryCode: strPtr("DE"),
		WIFIs:       []types.DeviceWirelessWIFISettings{{UID: "a", SSID: "office"}},
	}); err != nil {
		t.Fatalf("setup: %v", err)
	}

	ws, err := store.UpsertWirelessSettings(def.ID, types.DeviceWirelessSettings{
		WIFIs: []types.DeviceWirelessWIFISettings{{UID: "b", SSID: "guest"}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ws.CountryCode != nil {
		t.Errorf("expected CountryCode to have been cleared (full replace), got %+v", ws)
	}
	if len(ws.WIFIs) != 1 || ws.WIFIs[0].SSID != "guest" {
		t.Errorf("expected the old WIFI to be replaced, not merged, got %+v", ws.WIFIs)
	}
}

func TestUpsertWirelessSettingsAllNilDeletesRow(t *testing.T) {
	store, groupStore := newTestWirelessSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	if _, err := store.UpsertWirelessSettings(def.ID, types.DeviceWirelessSettings{CountryCode: strPtr("DE")}); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := store.UpsertWirelessSettings(def.ID, types.DeviceWirelessSettings{}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, err := store.GetWirelessSettingsByGroup(def.ID); err != ErrNotFound {
		t.Fatalf("expected the row to be deleted (ErrNotFound), got %v", err)
	}
}

func TestUpsertWirelessSettingsNilWIFIsMeansInherit(t *testing.T) {
	store, groupStore := newTestWirelessSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	// Override the list (WIFIs set).
	if _, err := store.UpsertWirelessSettings(def.ID, types.DeviceWirelessSettings{
		CountryCode: strPtr("DE"),
		WIFIs:       []types.DeviceWirelessWIFISettings{{UID: "a", SSID: "office"}},
	}); err != nil {
		t.Fatalf("setup: %v", err)
	}
	got, err := store.GetWirelessSettingsByGroup(def.ID)
	if err != nil || got.WIFIs == nil || len(got.WIFIs) != 1 {
		t.Fatalf("expected an overridden WIFI list, got %+v (err %v)", got.WIFIs, err)
	}

	// Disable the override (WIFIs nil, but keep the country code): the raw
	// read must now report WIFIs as nil (inherit), not an empty list.
	if _, err := store.UpsertWirelessSettings(def.ID, types.DeviceWirelessSettings{CountryCode: strPtr("DE")}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got, err = store.GetWirelessSettingsByGroup(def.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.WIFIs != nil {
		t.Errorf("expected WIFIs to be nil (inherit) after disabling the override, got %+v", got.WIFIs)
	}
}

func TestResolveEffectiveWirelessSettingsInheritsWIFIsAcrossCountryOnlyChild(t *testing.T) {
	store, groupStore := newTestWirelessSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)
	leaf, err := groupStore.AddGroup(def.ID, "Leaf")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	if _, err := store.UpsertWirelessSettings(def.ID, types.DeviceWirelessSettings{
		WIFIs: []types.DeviceWirelessWIFISettings{{UID: "a", SSID: "office"}},
	}); err != nil {
		t.Fatalf("setup: %v", err)
	}
	// The leaf overrides only the country code (WIFIs nil = inherit).
	if _, err := store.UpsertWirelessSettings(leaf.ID, types.DeviceWirelessSettings{CountryCode: strPtr("AT")}); err != nil {
		t.Fatalf("setup: %v", err)
	}

	effective, err := store.ResolveEffectiveWirelessSettings(leaf.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(effective.WIFIs) != 1 || effective.WIFIs[0].SSID != "office" {
		t.Errorf("expected the leaf to inherit the parent's WIFI list, got %+v", effective.WIFIs)
	}
	if effective.CountryCode != "AT" {
		t.Errorf("expected the leaf's own country code, got %q", effective.CountryCode)
	}
}

func TestDeletingGroupCascadesItsWirelessSettings(t *testing.T) {
	store, groupStore := newTestWirelessSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)
	leaf, err := groupStore.AddGroup(def.ID, "Leaf")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := store.UpsertWirelessSettings(leaf.ID, types.DeviceWirelessSettings{
		WIFIs: []types.DeviceWirelessWIFISettings{{UID: "a", SSID: "office"}},
	}); err != nil {
		t.Fatalf("setup: %v", err)
	}

	if err := groupStore.DeleteGroup(leaf.ID); err != nil {
		t.Fatalf("unexpected error deleting group: %v", err)
	}

	if _, err := store.GetWirelessSettingsByGroup(leaf.ID); err != ErrNotFound {
		t.Fatalf("expected the settings row (and its WIFIs) to be gone via ON DELETE CASCADE, got %v", err)
	}
}

func TestResolveEffectiveWirelessSettingsWalksAncestorChain(t *testing.T) {
	store, groupStore := newTestWirelessSettingsStore(t)
	global, def := globalAndDefault(t, groupStore)
	leaf, err := groupStore.AddGroup(def.ID, "Leaf")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	if _, err := store.UpsertWirelessSettings(global.ID, types.DeviceWirelessSettings{CountryCode: strPtr("DE")}); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := store.UpsertWirelessSettings(def.ID, types.DeviceWirelessSettings{
		WIFIs: []types.DeviceWirelessWIFISettings{{UID: "a", SSID: "office"}},
	}); err != nil {
		t.Fatalf("setup: %v", err)
	}

	effective, err := store.ResolveEffectiveWirelessSettings(leaf.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if effective.CountryCode != "DE" {
		t.Errorf("expected CountryCode inherited from global, got %q", effective.CountryCode)
	}
	if len(effective.WIFIs) != 1 || effective.WIFIs[0].SSID != "office" {
		t.Errorf("expected WIFIs inherited from default, got %+v", effective.WIFIs)
	}

	if _, err := store.UpsertWirelessSettings(leaf.ID, types.DeviceWirelessSettings{
		WIFIs: []types.DeviceWirelessWIFISettings{{UID: "b", SSID: "guest"}},
	}); err != nil {
		t.Fatalf("setup: %v", err)
	}
	effective, err = store.ResolveEffectiveWirelessSettings(leaf.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(effective.WIFIs) != 1 || effective.WIFIs[0].SSID != "guest" {
		t.Errorf("expected the leaf's own WIFIs override to win, got %+v", effective.WIFIs)
	}
	if effective.CountryCode != "DE" {
		t.Errorf("expected CountryCode to still be inherited from global, got %q", effective.CountryCode)
	}
}

func TestResolveEffectiveWirelessSettingsFallsBackToHardcodedDefault(t *testing.T) {
	store, groupStore := newTestWirelessSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	effective, err := store.ResolveEffectiveWirelessSettings(def.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	effectiveType := reflect.TypeOf(types.EffectiveDeviceWirelessSettings{})
	if effective.LogLevel != fallbackFor[int](effectiveType, "LogLevel") {
		t.Errorf("expected the hardcoded fallback, got %d", effective.LogLevel)
	}
	if effective.CountryCode != "" {
		t.Errorf("expected no country code configured to resolve to empty, got %q", effective.CountryCode)
	}
	if effective.WIFIs == nil || len(effective.WIFIs) != 0 {
		t.Errorf("expected an empty (non-nil) WIFI list, got %+v", effective.WIFIs)
	}
}

func TestResolveEffectiveWirelessSettingsForDeviceDelegatesViaGroupID(t *testing.T) {
	store, groupStore := newTestWirelessSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)
	deviceStore := &DefaultDeviceStore{DB: groupStore.DB}

	if _, err := store.UpsertWirelessSettings(def.ID, types.DeviceWirelessSettings{CountryCode: strPtr("DE")}); err != nil {
		t.Fatalf("setup: %v", err)
	}
	d, err := deviceStore.AddDevice("router-1", "abc123", "hash", def.ID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	effective, err := store.ResolveEffectiveWirelessSettingsForDevice(d.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if effective.CountryCode != "DE" {
		t.Errorf("expected the device's group override, got %q", effective.CountryCode)
	}
}

func TestUsteerSettingsDefaultInheritAndPerWifiFlag(t *testing.T) {
	store, groupStore := newTestWirelessSettingsStore(t)
	global, def := globalAndDefault(t, groupStore)

	// nothing set: the documented fallbacks
	e, err := store.ResolveEffectiveWirelessSettings(def.ID)
	if err != nil {
		t.Fatal(err)
	}
	if e.UsteerEnabled || e.UsteerLoadBalancingThreshold != 10 || e.UsteerBandSteeringThreshold != 15 ||
		e.UsteerRoamScanSNR != -65 || e.UsteerRoamTriggerSNR != -75 || e.UsteerSignalDiffThreshold != 8 {
		t.Errorf("unexpected fallbacks: %+v", e.EffectiveUsteerSettings)
	}

	// set at the top, inherited below; one value overridden in the child
	on := true
	if _, err := store.UpsertWirelessSettings(global.ID, types.DeviceWirelessSettings{
		CountryCode: strPtr("DE"),
		UsteerSettings: types.UsteerSettings{
			UsteerEnabled: &on, UsteerRoamScanSNR: intPtr(-60), UsteerSignalDiffThreshold: intPtr(0),
		},
	}); err != nil {
		t.Fatal(err)
	}
	no := false
	if _, err := store.UpsertWirelessSettings(def.ID, types.DeviceWirelessSettings{
		UsteerSettings: types.UsteerSettings{UsteerRoamScanSNR: intPtr(-70)},
		WIFIs:          []types.DeviceWirelessWIFISettings{{UID: "a", SSID: "office"}, {UID: "b", SSID: "guest", Usteer: &no}},
	}); err != nil {
		t.Fatal(err)
	}
	e, err = store.ResolveEffectiveWirelessSettings(def.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !e.UsteerEnabled || e.UsteerRoamScanSNR != -70 || e.UsteerSignalDiffThreshold != 0 || e.UsteerLoadBalancingThreshold != 10 {
		t.Errorf("unexpected inheritance: %+v", e.EffectiveUsteerSettings)
	}
	if len(e.WIFIs) != 2 || e.WIFIs[0].Usteer != nil || e.WIFIs[1].Usteer == nil || *e.WIFIs[1].Usteer {
		t.Errorf("the per-network flag must round-trip (nil = default, false = excluded): %+v", e.WIFIs)
	}

	// only usteer fields set is not an empty row
	if _, err := store.UpsertWirelessSettings(def.ID, types.DeviceWirelessSettings{UsteerSettings: types.UsteerSettings{UsteerEnabled: &no}}); err != nil {
		t.Fatal(err)
	}
	if got, err := store.GetWirelessSettingsByGroup(def.ID); err != nil || got.UsteerEnabled == nil || *got.UsteerEnabled {
		t.Errorf("a row that only sets usteer must be kept: %+v (err %v)", got.UsteerEnabled, err)
	}
}
