package db

import (
	"reflect"
	"testing"

	"controller/internal/types"
)

func strPtr(v string) *string { return &v }
func boolPtr(v bool) *bool    { return &v }

func TestGetSystemSettingsByGroupNotFound(t *testing.T) {
	store, groupStore := newTestSystemSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	if _, err := store.GetSystemSettingsByGroup(def.ID); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestUpsertSystemSettingsCreatesRow(t *testing.T) {
	store, groupStore := newTestSystemSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	ss, err := store.UpsertSystemSettings(def.ID, types.DeviceSystemSettings{
		Timezone:    strPtr("Europe/Vienna"),
		Timeservers: []string{"time.example.org"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ss.Timezone == nil || *ss.Timezone != "Europe/Vienna" {
		t.Errorf("unexpected settings: %+v", ss)
	}

	got, err := store.GetSystemSettingsByGroup(def.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Timezone == nil || *got.Timezone != "Europe/Vienna" {
		t.Errorf("unexpected persisted settings: %+v", got)
	}
	if len(got.Timeservers) != 1 || got.Timeservers[0] != "time.example.org" {
		t.Errorf("unexpected persisted timeservers: %+v", got.Timeservers)
	}
}

func TestUpsertSystemSettingsIsFullReplace(t *testing.T) {
	store, groupStore := newTestSystemSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	if _, err := store.UpsertSystemSettings(def.ID, types.DeviceSystemSettings{
		Timezone:            strPtr("Europe/Vienna"),
		RequireConsoleLogin: boolPtr(true),
	}); err != nil {
		t.Fatalf("setup: %v", err)
	}

	ss, err := store.UpsertSystemSettings(def.ID, types.DeviceSystemSettings{Timezone: strPtr("UTC")})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ss.Timezone == nil || *ss.Timezone != "UTC" {
		t.Errorf("expected Timezone=UTC, got %+v", ss)
	}
	if ss.RequireConsoleLogin != nil {
		t.Errorf("expected RequireConsoleLogin to have been cleared (full replace), got %+v", ss)
	}
}

func TestUpsertSystemSettingsAllNilDeletesRow(t *testing.T) {
	store, groupStore := newTestSystemSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	if _, err := store.UpsertSystemSettings(def.ID, types.DeviceSystemSettings{Timezone: strPtr("UTC")}); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := store.UpsertSystemSettings(def.ID, types.DeviceSystemSettings{}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, err := store.GetSystemSettingsByGroup(def.ID); err != ErrNotFound {
		t.Fatalf("expected the row to be deleted (ErrNotFound), got %v", err)
	}
}

func TestDeletingGroupCascadesItsSystemSettings(t *testing.T) {
	store, groupStore := newTestSystemSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)
	leaf, err := groupStore.AddGroup(def.ID, "Leaf")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := store.UpsertSystemSettings(leaf.ID, types.DeviceSystemSettings{Timezone: strPtr("UTC")}); err != nil {
		t.Fatalf("setup: %v", err)
	}

	if err := groupStore.DeleteGroup(leaf.ID); err != nil {
		t.Fatalf("unexpected error deleting group: %v", err)
	}

	if _, err := store.GetSystemSettingsByGroup(leaf.ID); err != ErrNotFound {
		t.Fatalf("expected the settings row to be gone via ON DELETE CASCADE, got %v", err)
	}
}

func TestResolveEffectiveSystemSettingsWalksAncestorChain(t *testing.T) {
	store, groupStore := newTestSystemSettingsStore(t)
	global, def := globalAndDefault(t, groupStore)
	leaf, err := groupStore.AddGroup(def.ID, "Leaf")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	if _, err := store.UpsertSystemSettings(global.ID, types.DeviceSystemSettings{LogLevelCron: intPtr(4)}); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := store.UpsertSystemSettings(def.ID, types.DeviceSystemSettings{Timezone: strPtr("Europe/Vienna")}); err != nil {
		t.Fatalf("setup: %v", err)
	}

	effective, err := store.ResolveEffectiveSystemSettings(leaf.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if effective.Timezone != "Europe/Vienna" {
		t.Errorf("expected Timezone inherited from default, got %q", effective.Timezone)
	}
	if effective.LogLevelCron != 4 {
		t.Errorf("expected LogLevelCron inherited from global, got %d", effective.LogLevelCron)
	}

	if _, err := store.UpsertSystemSettings(leaf.ID, types.DeviceSystemSettings{Timezone: strPtr("UTC")}); err != nil {
		t.Fatalf("setup: %v", err)
	}
	effective, err = store.ResolveEffectiveSystemSettings(leaf.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if effective.Timezone != "UTC" {
		t.Errorf("expected the leaf's own override to win, got %q", effective.Timezone)
	}
	if effective.LogLevelCron != 4 {
		t.Errorf("expected LogLevelCron to still be inherited from global, got %d", effective.LogLevelCron)
	}
}

func TestResolveEffectiveSystemSettingsFallsBackToHardcodedDefault(t *testing.T) {
	store, groupStore := newTestSystemSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	effective, err := store.ResolveEffectiveSystemSettings(def.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	effectiveType := reflect.TypeOf(types.EffectiveDeviceSystemSettings{})
	if effective.Timezone != fallbackFor[string](effectiveType, "Timezone") {
		t.Errorf("expected the hardcoded fallback, got %q", effective.Timezone)
	}
	if effective.LogLevelKernel != fallbackFor[int](effectiveType, "LogLevelKernel") {
		t.Errorf("expected the hardcoded fallback, got %d", effective.LogLevelKernel)
	}
	if len(effective.Timeservers) != 4 {
		t.Errorf("expected the hardcoded 4-timeserver default, got %+v", effective.Timeservers)
	}
}

func TestResolveEffectiveSystemSettingsForDeviceDelegatesViaGroupID(t *testing.T) {
	store, groupStore := newTestSystemSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)
	deviceStore := &DefaultDeviceStore{DB: groupStore.DB}

	if _, err := store.UpsertSystemSettings(def.ID, types.DeviceSystemSettings{Timezone: strPtr("UTC")}); err != nil {
		t.Fatalf("setup: %v", err)
	}
	d, err := deviceStore.AddDevice("router-1", "abc123", "hash", def.ID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	effective, err := store.ResolveEffectiveSystemSettingsForDevice(d.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if effective.Timezone != "UTC" {
		t.Errorf("expected the device's group override, got %q", effective.Timezone)
	}
}
