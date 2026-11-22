package db

import (
	"testing"

	"controller/internal/types"
)

func TestUpsertSSHSettingsPersistsKeysAndIsFullReplace(t *testing.T) {
	store, groupStore := newTestSSHSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	if _, err := store.UpsertSSHSettings(def.ID, types.DeviceSSHSettings{
		Port:           intPtr(2222),
		AuthorizedKeys: []string{"ssh-ed25519 AAAA a@b"},
	}); err != nil {
		t.Fatalf("setup: %v", err)
	}
	got, err := store.GetSSHSettingsByGroup(def.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Port == nil || *got.Port != 2222 || len(got.AuthorizedKeys) != 1 {
		t.Errorf("unexpected persisted settings: %+v", got)
	}

	if _, err := store.UpsertSSHSettings(def.ID, types.DeviceSSHSettings{PasswordAuth: boolPtr(false)}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got, err = store.GetSSHSettingsByGroup(def.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Port != nil || got.AuthorizedKeys != nil || got.PasswordAuth == nil || *got.PasswordAuth {
		t.Errorf("expected a full replace (omitted fields back to inherit), got %+v", got)
	}
}

func TestUpsertSSHSettingsKeepsAnEmptyKeyListApartFromInherit(t *testing.T) {
	store, groupStore := newTestSSHSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	if _, err := store.UpsertSSHSettings(def.ID, types.DeviceSSHSettings{AuthorizedKeys: []string{}}); err != nil {
		t.Fatalf("setup: %v", err)
	}
	got, err := store.GetSSHSettingsByGroup(def.ID)
	if err != nil {
		t.Fatalf("an empty key list is an override, the row must exist: %v", err)
	}
	if got.AuthorizedKeys == nil || len(got.AuthorizedKeys) != 0 {
		t.Errorf("expected an empty (non-nil) key list, got %#v", got.AuthorizedKeys)
	}
}

func TestUpsertSSHSettingsAllNilDeletesRow(t *testing.T) {
	store, groupStore := newTestSSHSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	if _, err := store.UpsertSSHSettings(def.ID, types.DeviceSSHSettings{Port: intPtr(2222)}); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := store.UpsertSSHSettings(def.ID, types.DeviceSSHSettings{}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := store.GetSSHSettingsByGroup(def.ID); err != ErrNotFound {
		t.Fatalf("expected the row to be deleted, got %v", err)
	}
}

func TestResolveEffectiveSSHSettings(t *testing.T) {
	store, groupStore := newTestSSHSettingsStore(t)
	global, def := globalAndDefault(t, groupStore)
	leaf, err := groupStore.AddGroup(def.ID, "Leaf")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	// nothing set anywhere: OpenWrt's own defaults, authorized_keys not managed
	eff, err := store.ResolveEffectiveSSHSettings(leaf.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !eff.Enabled || eff.Port != 22 || !eff.PasswordAuth || !eff.RootPasswordAuth || eff.AuthorizedKeys != nil {
		t.Errorf("expected OpenWrt's defaults and unmanaged keys, got %+v", eff)
	}

	if _, err := store.UpsertSSHSettings(global.ID, types.DeviceSSHSettings{
		Port: intPtr(2222), AuthorizedKeys: []string{"ssh-ed25519 AAAA global"},
	}); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := store.UpsertSSHSettings(def.ID, types.DeviceSSHSettings{PasswordAuth: boolPtr(false)}); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := store.UpsertSSHSettings(leaf.ID, types.DeviceSSHSettings{AuthorizedKeys: []string{"ssh-ed25519 AAAA leaf"}}); err != nil {
		t.Fatalf("setup: %v", err)
	}

	eff, err = store.ResolveEffectiveSSHSettings(leaf.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if eff.Port != 2222 || eff.PasswordAuth {
		t.Errorf("expected Port from global and PasswordAuth from default, got %+v", eff)
	}
	if len(eff.AuthorizedKeys) != 1 || eff.AuthorizedKeys[0] != "ssh-ed25519 AAAA leaf" {
		t.Errorf("expected the leaf's own key list to replace the inherited one, got %+v", eff.AuthorizedKeys)
	}
}
