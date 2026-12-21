package db

import (
	"os"
	"testing"

	"controller/internal/config"
	"controller/internal/types"
)

func TestGetGlobalSystemSettingsNotFoundWhenNoOverridesExist(t *testing.T) {
	store := newTestGlobalSystemSettingsStore(t)

	if _, err := store.GetGlobalSystemSettings(); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestUpsertGlobalSystemSettingsCreatesRow(t *testing.T) {
	store := newTestGlobalSystemSettingsStore(t)

	gs, err := store.UpsertGlobalSystemSettings(types.GlobalSystemSettings{
		DeviceOnboardingPassphrase: strPtr("secret"),
		DeviceControllerEndpoint:   strPtr("controller.example.org"),
		DeviceControllerPort:       intPtr(8883),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gs.ID != globalSystemSettingsID {
		t.Errorf("expected the singleton's fixed ID (%d), got %d", globalSystemSettingsID, gs.ID)
	}

	got, err := store.GetGlobalSystemSettings()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.DeviceControllerEndpoint == nil || *got.DeviceControllerEndpoint != "controller.example.org" {
		t.Errorf("unexpected settings: %+v", got)
	}
	if got.DeviceControllerPort == nil || *got.DeviceControllerPort != 8883 {
		t.Errorf("unexpected settings: %+v", got)
	}
}

func TestUpsertGlobalSystemSettingsReplacesExistingRow(t *testing.T) {
	store := newTestGlobalSystemSettingsStore(t)

	if _, err := store.UpsertGlobalSystemSettings(types.GlobalSystemSettings{
		DeviceControllerEndpoint: strPtr("first.example.org"),
		DeviceControllerPort:     intPtr(8883),
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, err := store.UpsertGlobalSystemSettings(types.GlobalSystemSettings{
		DeviceControllerEndpoint: strPtr("second.example.org"),
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err := store.GetGlobalSystemSettings()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.DeviceControllerEndpoint == nil || *got.DeviceControllerEndpoint != "second.example.org" {
		t.Errorf("expected the second upsert to fully replace the first, got %+v", got)
	}
	if got.DeviceControllerPort != nil {
		t.Errorf("expected the omitted field to revert to nil (full-replace, not a patch), got %+v", got)
	}
}

func TestUpsertGlobalSystemSettingsAllNilDeletesRow(t *testing.T) {
	store := newTestGlobalSystemSettingsStore(t)
	if _, err := store.UpsertGlobalSystemSettings(types.GlobalSystemSettings{
		DeviceControllerEndpoint: strPtr("first.example.org"),
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, err := store.UpsertGlobalSystemSettings(types.GlobalSystemSettings{}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, err := store.GetGlobalSystemSettings(); err != ErrNotFound {
		t.Errorf("expected the row to be deleted once every field is nil, got %v", err)
	}
}

func TestDeleteGlobalSystemSettingsIsIdempotent(t *testing.T) {
	store := newTestGlobalSystemSettingsStore(t)

	if err := store.DeleteGlobalSystemSettings(); err != nil {
		t.Fatalf("expected deleting a non-existent row to be a no-op, got %v", err)
	}
}

func TestResolveEffectiveGlobalSystemSettingsFallsBackToEnvWhenNoRowExists(t *testing.T) {
	os.Setenv(config.ENV_DEVICE_CONTROLLER_ENDPOINT, "env.example.org")
	os.Setenv(config.ENV_DEVICE_CONTROLLER_PORT, "9999")
	os.Setenv(config.ENV_DEVICE_ONBOARDING_PASSPHRASE, "env-passphrase")
	defer os.Unsetenv(config.ENV_DEVICE_CONTROLLER_ENDPOINT)
	defer os.Unsetenv(config.ENV_DEVICE_CONTROLLER_PORT)
	defer os.Unsetenv(config.ENV_DEVICE_ONBOARDING_PASSPHRASE)

	store := newTestGlobalSystemSettingsStore(t)

	got, err := store.ResolveEffectiveGlobalSystemSettings()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.DeviceControllerEndpoint != "env.example.org" || got.DeviceControllerPort != 9999 || got.DeviceOnboardingPassphrase != "env-passphrase" {
		t.Errorf("expected every field to fall back to its env var, got %+v", got)
	}
}

// TestResolveEffectiveGlobalSystemSettingsPrefersEnvOverDBOverride guards
// the deliberately-reversed precedence for this one settings kind (every
// other settings kind's own PUT still wins over its env-var fallback -
// this is the opposite, on purpose): an env var the operator actually set
// always wins over a WebUI-set DB override, so a leftover DB override can
// never silently shadow deployment-level config the operator controls
// directly.
func TestResolveEffectiveGlobalSystemSettingsPrefersEnvOverDBOverride(t *testing.T) {
	os.Setenv(config.ENV_DEVICE_CONTROLLER_ENDPOINT, "env.example.org")
	defer os.Unsetenv(config.ENV_DEVICE_CONTROLLER_ENDPOINT)

	store := newTestGlobalSystemSettingsStore(t)
	if _, err := store.UpsertGlobalSystemSettings(types.GlobalSystemSettings{
		DeviceControllerEndpoint: strPtr("db.example.org"),
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err := store.ResolveEffectiveGlobalSystemSettings()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.DeviceControllerEndpoint != "env.example.org" {
		t.Errorf("expected the env var to win over the DB override, got %+v", got)
	}
}

// TestResolveEffectiveGlobalSystemSettingsMixesDBAndEnvPerField: the
// precedence is decided per field, not globally - a field with no env var
// set still falls back to its own DB override even though a sibling field
// is env-governed.
func TestResolveEffectiveGlobalSystemSettingsMixesDBAndEnvPerField(t *testing.T) {
	os.Setenv(config.ENV_DEVICE_CONTROLLER_PORT, "9999")
	defer os.Unsetenv(config.ENV_DEVICE_CONTROLLER_PORT)

	store := newTestGlobalSystemSettingsStore(t)
	if _, err := store.UpsertGlobalSystemSettings(types.GlobalSystemSettings{
		DeviceControllerEndpoint: strPtr("db.example.org"),
		DeviceControllerPort:     intPtr(1234),
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err := store.ResolveEffectiveGlobalSystemSettings()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.DeviceControllerEndpoint != "db.example.org" {
		t.Errorf("expected the DB override to apply for the field with no env var set, got %+v", got)
	}
	if got.DeviceControllerPort != 9999 {
		t.Errorf("expected the env var to win over the DB override for the field it governs, got %+v", got)
	}
}

func TestResolveEffectiveGlobalSystemSettingsRepoFieldsDefault(t *testing.T) {
	store := newTestGlobalSystemSettingsStore(t)

	got, err := store.ResolveEffectiveGlobalSystemSettings()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.RepoMirror != config.DefaultRepoMirror {
		t.Errorf("expected the default mirror, got %q", got.RepoMirror)
	}
	if got.RepoURL != config.RepoMirrorBaseURL(config.DefaultRepoMirror) {
		t.Errorf("expected the default mirror's base URL, got %q", got.RepoURL)
	}
	if got.RepoCAFile != "" {
		t.Errorf("expected an empty repo CA file by default, got %q", got.RepoCAFile)
	}
	if got.RepoSigningPubkeyB64 != config.DefaultRepoSigningPubkeyB64 {
		t.Errorf("expected the default signing pubkey, got %q", got.RepoSigningPubkeyB64)
	}
}

func TestResolveEffectiveGlobalSystemSettingsRepoDBOverride(t *testing.T) {
	store := newTestGlobalSystemSettingsStore(t)
	if _, err := store.UpsertGlobalSystemSettings(types.GlobalSystemSettings{
		RepoMirror:           strPtr("codeberg"),
		RepoCAFile:           strPtr("/etc/repo/ca.crt"),
		RepoSigningPubkeyB64: strPtr("c2lnbmluZy1rZXk="),
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err := store.ResolveEffectiveGlobalSystemSettings()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.RepoMirror != "codeberg" {
		t.Errorf("expected the DB mirror override, got %q", got.RepoMirror)
	}
	if got.RepoURL != config.RepoMirrorBaseURL("codeberg") {
		t.Errorf("expected the repo URL to follow the DB mirror override, got %q", got.RepoURL)
	}
	if got.RepoCAFile != "/etc/repo/ca.crt" || got.RepoSigningPubkeyB64 != "c2lnbmluZy1rZXk=" {
		t.Errorf("unexpected repo overrides: %+v", got)
	}
}

func TestResolveEffectiveGlobalSystemSettingsRepoURLOverrideWinsOverMirror(t *testing.T) {
	store := newTestGlobalSystemSettingsStore(t)
	if _, err := store.UpsertGlobalSystemSettings(types.GlobalSystemSettings{
		RepoMirror: strPtr("codeberg"),
		RepoURL:    strPtr("https://repo.example.org:8444"),
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err := store.ResolveEffectiveGlobalSystemSettings()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.RepoURL != "https://repo.example.org:8444" {
		t.Errorf("expected a custom repo URL to win over the mirror, got %q", got.RepoURL)
	}
}

func TestResolveEffectiveGlobalSystemSettingsRepoEnvWinsOverDB(t *testing.T) {
	os.Setenv(config.ENV_REPO_URL, "https://env.example.org:8444")
	defer os.Unsetenv(config.ENV_REPO_URL)

	store := newTestGlobalSystemSettingsStore(t)
	if _, err := store.UpsertGlobalSystemSettings(types.GlobalSystemSettings{
		RepoURL: strPtr("https://db.example.org:8444"),
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err := store.ResolveEffectiveGlobalSystemSettings()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.RepoURL != "https://env.example.org:8444" {
		t.Errorf("expected the env var to win over the DB override, got %q", got.RepoURL)
	}
}

func TestIsRepoURLConfigured(t *testing.T) {
	store := newTestGlobalSystemSettingsStore(t)

	if IsRepoURLConfigured(store) {
		t.Error("expected false when nothing is configured")
	}

	if _, err := store.UpsertGlobalSystemSettings(types.GlobalSystemSettings{
		RepoURL: strPtr("https://repo.example.org:8444"),
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !IsRepoURLConfigured(store) {
		t.Error("expected true once a repo_url DB override exists")
	}
}
