package db

import (
	"reflect"
	"testing"

	"controller/internal/types"
)

func intPtr(v int) *int { return &v }

func TestGetGeneralSettingsByGroupNotFound(t *testing.T) {
	store, groupStore := newTestGeneralSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	if _, err := store.GetGeneralSettingsByGroup(def.ID); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestUpsertGeneralSettingsCreatesRow(t *testing.T) {
	store, groupStore := newTestGeneralSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	gs, err := store.UpsertGeneralSettings(def.ID, intPtr(30), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gs.MonitorIntervalSeconds == nil || *gs.MonitorIntervalSeconds != 30 {
		t.Errorf("unexpected settings: %+v", gs)
	}
	if gs.StatsRetentionHours != nil {
		t.Errorf("expected StatsRetentionHours to stay nil, got %+v", gs)
	}

	got, err := store.GetGeneralSettingsByGroup(def.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.MonitorIntervalSeconds == nil || *got.MonitorIntervalSeconds != 30 {
		t.Errorf("unexpected persisted settings: %+v", got)
	}
}

func TestUpsertGeneralSettingsIsFullReplace(t *testing.T) {
	store, groupStore := newTestGeneralSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	if _, err := store.UpsertGeneralSettings(def.ID, intPtr(30), intPtr(48)); err != nil {
		t.Fatalf("setup: %v", err)
	}

	// Re-upsert with only one field set - the other must revert to nil
	// (inherit), not keep its previous value.
	gs, err := store.UpsertGeneralSettings(def.ID, intPtr(45), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gs.MonitorIntervalSeconds == nil || *gs.MonitorIntervalSeconds != 45 {
		t.Errorf("expected MonitorIntervalSeconds=45, got %+v", gs)
	}
	if gs.StatsRetentionHours != nil {
		t.Errorf("expected StatsRetentionHours to have been cleared (full replace), got %+v", gs)
	}
}

func TestUpsertGeneralSettingsBothNilDeletesRow(t *testing.T) {
	store, groupStore := newTestGeneralSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	if _, err := store.UpsertGeneralSettings(def.ID, intPtr(30), nil); err != nil {
		t.Fatalf("setup: %v", err)
	}

	if _, err := store.UpsertGeneralSettings(def.ID, nil, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, err := store.GetGeneralSettingsByGroup(def.ID); err != ErrNotFound {
		t.Fatalf("expected the row to be deleted (ErrNotFound), got %v", err)
	}
}

func TestDeleteGeneralSettingsIsIdempotent(t *testing.T) {
	store, groupStore := newTestGeneralSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	if err := store.DeleteGeneralSettings(def.ID); err != nil {
		t.Fatalf("expected no error deleting settings that never existed, got %v", err)
	}

	if _, err := store.UpsertGeneralSettings(def.ID, intPtr(30), nil); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := store.DeleteGeneralSettings(def.ID); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := store.GetGeneralSettingsByGroup(def.ID); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestDeletingGroupCascadesItsGeneralSettings(t *testing.T) {
	store, groupStore := newTestGeneralSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)
	leaf, err := groupStore.AddGroup(def.ID, "Leaf")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := store.UpsertGeneralSettings(leaf.ID, intPtr(30), nil); err != nil {
		t.Fatalf("setup: %v", err)
	}

	if err := groupStore.DeleteGroup(leaf.ID); err != nil {
		t.Fatalf("unexpected error deleting group: %v", err)
	}

	if _, err := store.GetGeneralSettingsByGroup(leaf.ID); err != ErrNotFound {
		t.Fatalf("expected the settings row to be gone via ON DELETE CASCADE, got %v", err)
	}
}

// TestResolveEffectiveSettingsWalksAncestorChain is the resolver's actual
// point: global -> default -> leaf, each overriding a different field.
// The leaf's resolved value must pick up its own override, inherit the
// nearest ancestor's override for the field it doesn't set itself, and
// fall back to the hardcoded default for whatever nothing in the whole
// chain sets.
func TestResolveEffectiveSettingsWalksAncestorChain(t *testing.T) {
	store, groupStore := newTestGeneralSettingsStore(t)
	global, def := globalAndDefault(t, groupStore)
	leaf, err := groupStore.AddGroup(def.ID, "Leaf")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	// global sets StatsRetentionHours only.
	if _, err := store.UpsertGeneralSettings(global.ID, nil, intPtr(720)); err != nil {
		t.Fatalf("setup: %v", err)
	}
	// default sets MonitorIntervalSeconds only.
	if _, err := store.UpsertGeneralSettings(def.ID, intPtr(30), nil); err != nil {
		t.Fatalf("setup: %v", err)
	}
	// leaf sets nothing - inherits both.

	effective, err := store.ResolveEffectiveSettings(leaf.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if effective.MonitorIntervalSeconds != 30 {
		t.Errorf("expected MonitorIntervalSeconds inherited from default (30), got %d", effective.MonitorIntervalSeconds)
	}
	if effective.StatsRetentionHours != 720 {
		t.Errorf("expected StatsRetentionHours inherited from global (720), got %d", effective.StatsRetentionHours)
	}

	// Now override MonitorIntervalSeconds directly on the leaf - it must
	// win over default's value.
	if _, err := store.UpsertGeneralSettings(leaf.ID, intPtr(15), nil); err != nil {
		t.Fatalf("setup: %v", err)
	}
	effective, err = store.ResolveEffectiveSettings(leaf.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if effective.MonitorIntervalSeconds != 15 {
		t.Errorf("expected the leaf's own override (15) to win, got %d", effective.MonitorIntervalSeconds)
	}
	if effective.StatsRetentionHours != 720 {
		t.Errorf("expected StatsRetentionHours to still be inherited from global (720), got %d", effective.StatsRetentionHours)
	}
}

// TestResolveEffectiveSettingsFallsBackToHardcodedDefault covers the case
// nothing in the whole chain (including global) sets anything at all.
func TestResolveEffectiveSettingsFallsBackToHardcodedDefault(t *testing.T) {
	store, groupStore := newTestGeneralSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	effective, err := store.ResolveEffectiveSettings(def.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	effectiveType := reflect.TypeOf(types.EffectiveGeneralSettings{})
	if effective.MonitorIntervalSeconds != fallbackFor[int](effectiveType, "MonitorIntervalSeconds") {
		t.Errorf("expected the hardcoded fallback, got %d", effective.MonitorIntervalSeconds)
	}
	if effective.StatsRetentionHours != fallbackFor[int](effectiveType, "StatsRetentionHours") {
		t.Errorf("expected the hardcoded fallback, got %d", effective.StatsRetentionHours)
	}
}

func TestResolveEffectiveSettingsUnknownGroupReturnsNotFound(t *testing.T) {
	store, _ := newTestGeneralSettingsStore(t)

	if _, err := store.ResolveEffectiveSettings(999); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestResolveEffectiveSettingsForDeviceDelegatesViaGroupID(t *testing.T) {
	store, groupStore := newTestGeneralSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)
	deviceStore := &DefaultDeviceStore{DB: groupStore.DB}

	if _, err := store.UpsertGeneralSettings(def.ID, intPtr(45), nil); err != nil {
		t.Fatalf("setup: %v", err)
	}
	d, err := deviceStore.AddDevice("router-1", "abc123", "hash", def.ID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	effective, err := store.ResolveEffectiveSettingsForDevice(d.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if effective.MonitorIntervalSeconds != 45 {
		t.Errorf("expected the device's group override (45), got %d", effective.MonitorIntervalSeconds)
	}
}

func TestResolveEffectiveSettingsForDeviceUnknownDeviceReturnsNotFound(t *testing.T) {
	store, _ := newTestGeneralSettingsStore(t)

	if _, err := store.ResolveEffectiveSettingsForDevice(999); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}
