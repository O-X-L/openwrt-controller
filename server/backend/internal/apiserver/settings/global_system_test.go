package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-playground/validator/v10"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/types"
)

var errBoom = errors.New("boom")

func TestHandleGlobalSystemGetSynthesizesAllNilWhenNoOverridesExist(t *testing.T) {
	store := &db.DataStore{
		GlobalSystemSettings: &db.TestMockGlobalSystemSettingsStore{
			GetGlobalSystemSettingsFunc: func() (types.GlobalSystemSettings, error) {
				return types.GlobalSystemSettings{}, db.ErrNotFound
			},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/settings/global_system", nil)
	rec := httptest.NewRecorder()
	HandleGlobalSystemGet(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var gs types.GlobalSystemSettings
	if err := json.Unmarshal(rec.Body.Bytes(), &gs); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if gs.DeviceControllerEndpoint != nil || gs.DeviceControllerPort != nil {
		t.Errorf("expected an all-nil synthesized object, got %+v", gs)
	}
}

func TestHandleGlobalSystemGetReturnsExistingOverrides(t *testing.T) {
	endpoint := "controller.example.org"
	store := &db.DataStore{
		GlobalSystemSettings: &db.TestMockGlobalSystemSettingsStore{
			GetGlobalSystemSettingsFunc: func() (types.GlobalSystemSettings, error) {
				return types.GlobalSystemSettings{DeviceControllerEndpoint: &endpoint}, nil
			},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/settings/global_system", nil)
	rec := httptest.NewRecorder()
	HandleGlobalSystemGet(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var gs types.GlobalSystemSettings
	if err := json.Unmarshal(rec.Body.Bytes(), &gs); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if gs.DeviceControllerEndpoint == nil || *gs.DeviceControllerEndpoint != endpoint {
		t.Errorf("unexpected settings in response: %+v", gs)
	}
}

func TestHandleGlobalSystemGetReportsOnboardingBlockedWhenRequiredSettingsMissing(t *testing.T) {
	store := &db.DataStore{
		GlobalSystemSettings: &db.TestMockGlobalSystemSettingsStore{
			GetGlobalSystemSettingsFunc: func() (types.GlobalSystemSettings, error) {
				return types.GlobalSystemSettings{}, db.ErrNotFound
			},
			ResolveEffectiveGlobalSystemSettingsFunc: func() (types.EffectiveGlobalSystemSettings, error) {
				// Neither field set anywhere (DB nor env) - mirrors a fresh
				// install before an operator has configured anything.
				return types.EffectiveGlobalSystemSettings{
					DeviceControllerEndpoint: "",
					DeviceControllerPort:     8883,
				}, nil
			},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/settings/global_system", nil)
	rec := httptest.NewRecorder()
	HandleGlobalSystemGet(store)(rec, req)

	var resp GlobalSystemGetResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if !resp.OnboardingBlocked {
		t.Errorf("expected onboarding_blocked=true when the effective endpoint is empty, got %+v", resp)
	}
	if resp.DeviceOnboardingPassphraseSet {
		t.Errorf("expected device_onboarding_passphrase_set=false, got %+v", resp)
	}
}

func TestHandleGlobalSystemGetReportsPassphraseSetWithoutLeakingValue(t *testing.T) {
	store := &db.DataStore{
		GlobalSystemSettings: &db.TestMockGlobalSystemSettingsStore{
			GetGlobalSystemSettingsFunc: func() (types.GlobalSystemSettings, error) {
				return types.GlobalSystemSettings{}, db.ErrNotFound
			},
			ResolveEffectiveGlobalSystemSettingsFunc: func() (types.EffectiveGlobalSystemSettings, error) {
				return types.EffectiveGlobalSystemSettings{
					DeviceOnboardingPassphrase: "super-secret",
					DeviceControllerEndpoint:   "controller.example.org",
					DeviceControllerPort:       8883,
				}, nil
			},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/settings/global_system", nil)
	rec := httptest.NewRecorder()
	HandleGlobalSystemGet(store)(rec, req)

	if bytes.Contains(rec.Body.Bytes(), []byte("super-secret")) {
		t.Fatalf("response leaked the raw passphrase: %s", rec.Body.String())
	}

	var resp GlobalSystemGetResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if !resp.DeviceOnboardingPassphraseSet {
		t.Errorf("expected device_onboarding_passphrase_set=true, got %+v", resp)
	}
	if resp.OnboardingBlocked {
		t.Errorf("expected onboarding_blocked=false when both required fields resolve non-empty, got %+v", resp)
	}
	if resp.EffectiveDeviceControllerEndpoint != "controller.example.org" || resp.EffectiveDeviceControllerPort != 8883 {
		t.Errorf("unexpected effective values in response: %+v", resp)
	}
}

// TestHandleGlobalSystemGetReportsEnvSetFlags guards the WebUI's
// read-only-when-env-set guard: these flags must reflect the operator
// actually configuring the env var, not merely resolve()'s hardcoded
// defaults kicking in.
func TestHandleGlobalSystemGetReportsEnvSetFlags(t *testing.T) {
	store := &db.DataStore{
		GlobalSystemSettings: &db.TestMockGlobalSystemSettingsStore{
			GetGlobalSystemSettingsFunc: func() (types.GlobalSystemSettings, error) {
				return types.GlobalSystemSettings{}, db.ErrNotFound
			},
			ResolveEffectiveGlobalSystemSettingsFunc: func() (types.EffectiveGlobalSystemSettings, error) {
				return types.EffectiveGlobalSystemSettings{
					DeviceControllerEndpoint: "openwrt.internal",
					DeviceControllerPort:     8883,
				}, nil
			},
		},
	}

	t.Run("nothing configured via env", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/settings/global_system", nil)
		rec := httptest.NewRecorder()
		HandleGlobalSystemGet(store)(rec, req)

		var resp GlobalSystemGetResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if resp.DeviceControllerEndpointEnvSet || resp.DeviceControllerPortEnvSet || resp.DeviceOnboardingPassphraseEnvSet {
			t.Errorf("expected every env-set flag to be false, got %+v", resp)
		}
	})

	t.Run("endpoint configured via env", func(t *testing.T) {
		t.Setenv(config.ENV_DEVICE_CONTROLLER_ENDPOINT, "controller.example.org")

		req := httptest.NewRequest(http.MethodGet, "/api/settings/global_system", nil)
		rec := httptest.NewRecorder()
		HandleGlobalSystemGet(store)(rec, req)

		var resp GlobalSystemGetResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("failed to decode response: %v", err)
		}
		if !resp.DeviceControllerEndpointEnvSet {
			t.Errorf("expected device_controller_endpoint_env_set=true, got %+v", resp)
		}
		if resp.DeviceControllerPortEnvSet || resp.DeviceOnboardingPassphraseEnvSet {
			t.Errorf("expected only the endpoint flag to be true, got %+v", resp)
		}
	})
}

func TestHandleGlobalSystemGetStoreErrorReturns500(t *testing.T) {
	store := &db.DataStore{
		GlobalSystemSettings: &db.TestMockGlobalSystemSettingsStore{
			GetGlobalSystemSettingsFunc: func() (types.GlobalSystemSettings, error) {
				return types.GlobalSystemSettings{}, errBoom
			},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/settings/global_system", nil)
	rec := httptest.NewRecorder()
	HandleGlobalSystemGet(store)(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
}

func TestHandleGlobalSystemGetResolveEffectiveErrorReturns500(t *testing.T) {
	store := &db.DataStore{
		GlobalSystemSettings: &db.TestMockGlobalSystemSettingsStore{
			ResolveEffectiveGlobalSystemSettingsFunc: func() (types.EffectiveGlobalSystemSettings, error) {
				return types.EffectiveGlobalSystemSettings{}, errBoom
			},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/settings/global_system", nil)
	rec := httptest.NewRecorder()
	HandleGlobalSystemGet(store)(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
}

func TestHandleGlobalSystemPutSetsOnlyProvidedField(t *testing.T) {
	var upserted types.GlobalSystemSettings
	store := &db.DataStore{
		GlobalSystemSettings: &db.TestMockGlobalSystemSettingsStore{
			UpsertGlobalSystemSettingsFunc: func(fields types.GlobalSystemSettings) (types.GlobalSystemSettings, error) {
				upserted = fields
				return fields, nil
			},
		},
	}

	body := []byte(`{"device_controller_endpoint":"new.example.org"}`)
	req := httptest.NewRequest(http.MethodPut, "/api/settings/global_system", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	HandleGlobalSystemPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if upserted.DeviceControllerEndpoint == nil || *upserted.DeviceControllerEndpoint != "new.example.org" {
		t.Errorf("expected the given field to be set, got %+v", upserted)
	}
	// With no existing row, every omitted field stays nil (there's nothing to
	// preserve, and nothing was explicitly provided).
	if upserted.DeviceOnboardingPassphrase != nil || upserted.DeviceControllerPort != nil ||
		upserted.RepoMirror != nil || upserted.RepoURL != nil || upserted.RepoCAFile != nil || upserted.RepoSigningPubkeyB64 != nil {
		t.Errorf("expected every omitted field to stay nil, got %+v", upserted)
	}
}

// TestHandleGlobalSystemPutOmittedPassphrasePreservesExisting guards the
// one deliberate exception to this endpoint's full-replace semantics: since
// GET never echoes the passphrase back (it's a secret), the WebUI has no
// value to resend when it only means to change something else - omitting
// the key must leave whatever's already stored alone, not null it out.
func TestHandleGlobalSystemPutOmittedPassphrasePreservesExisting(t *testing.T) {
	existing := "already-set-passphrase"
	var upserted types.GlobalSystemSettings
	store := &db.DataStore{
		GlobalSystemSettings: &db.TestMockGlobalSystemSettingsStore{
			GetGlobalSystemSettingsFunc: func() (types.GlobalSystemSettings, error) {
				return types.GlobalSystemSettings{DeviceOnboardingPassphrase: &existing}, nil
			},
			UpsertGlobalSystemSettingsFunc: func(fields types.GlobalSystemSettings) (types.GlobalSystemSettings, error) {
				upserted = fields
				return fields, nil
			},
		},
	}

	// No "device_onboarding_passphrase" key at all - only the endpoint is
	// being changed.
	body := []byte(`{"device_controller_endpoint":"new.example.org"}`)
	req := httptest.NewRequest(http.MethodPut, "/api/settings/global_system", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	HandleGlobalSystemPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if upserted.DeviceOnboardingPassphrase == nil || *upserted.DeviceOnboardingPassphrase != existing {
		t.Errorf("expected the existing passphrase to be carried forward untouched, got %+v", upserted)
	}
}

// TestHandleGlobalSystemPutExplicitNullPassphraseClearsIt guards the other
// half of that same exception: an explicit `null` (as opposed to the key
// being entirely absent) still clears it, same as every other field.
func TestHandleGlobalSystemPutExplicitNullPassphraseClearsIt(t *testing.T) {
	existing := "already-set-passphrase"
	var upserted types.GlobalSystemSettings
	store := &db.DataStore{
		GlobalSystemSettings: &db.TestMockGlobalSystemSettingsStore{
			GetGlobalSystemSettingsFunc: func() (types.GlobalSystemSettings, error) {
				return types.GlobalSystemSettings{DeviceOnboardingPassphrase: &existing}, nil
			},
			UpsertGlobalSystemSettingsFunc: func(fields types.GlobalSystemSettings) (types.GlobalSystemSettings, error) {
				upserted = fields
				return fields, nil
			},
		},
	}

	body := []byte(`{"device_onboarding_passphrase":null}`)
	req := httptest.NewRequest(http.MethodPut, "/api/settings/global_system", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	HandleGlobalSystemPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if upserted.DeviceOnboardingPassphrase != nil {
		t.Errorf("expected an explicit null to clear the passphrase, got %+v", upserted)
	}
}

// TestHandleGlobalSystemPutNewPassphraseOverridesExisting is the third leg:
// a present, non-null value always overrides whatever was stored before.
func TestHandleGlobalSystemPutNewPassphraseOverridesExisting(t *testing.T) {
	existing := "old-passphrase"
	var upserted types.GlobalSystemSettings
	store := &db.DataStore{
		GlobalSystemSettings: &db.TestMockGlobalSystemSettingsStore{
			GetGlobalSystemSettingsFunc: func() (types.GlobalSystemSettings, error) {
				return types.GlobalSystemSettings{DeviceOnboardingPassphrase: &existing}, nil
			},
			UpsertGlobalSystemSettingsFunc: func(fields types.GlobalSystemSettings) (types.GlobalSystemSettings, error) {
				upserted = fields
				return fields, nil
			},
		},
	}

	body, _ := json.Marshal(GlobalSystemPutRequest{DeviceOnboardingPassphrase: strPtr("new-passphrase")})
	req := httptest.NewRequest(http.MethodPut, "/api/settings/global_system", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	HandleGlobalSystemPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if upserted.DeviceOnboardingPassphrase == nil || *upserted.DeviceOnboardingPassphrase != "new-passphrase" {
		t.Errorf("expected the new passphrase to override the existing one, got %+v", upserted)
	}
}

// TestHandleGlobalSystemPutOmittedPassphraseLookupErrorReturns500 guards the
// error path of the extra DB lookup omitting the passphrase key now
// requires.
func TestHandleGlobalSystemPutOmittedPassphraseLookupErrorReturns500(t *testing.T) {
	store := &db.DataStore{
		GlobalSystemSettings: &db.TestMockGlobalSystemSettingsStore{
			GetGlobalSystemSettingsFunc: func() (types.GlobalSystemSettings, error) {
				return types.GlobalSystemSettings{}, errBoom
			},
		},
	}

	body := []byte(`{"device_controller_endpoint":"new.example.org"}`)
	req := httptest.NewRequest(http.MethodPut, "/api/settings/global_system", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	HandleGlobalSystemPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
}

func TestHandleGlobalSystemPutRejectsMalformedJSON(t *testing.T) {
	store := &db.DataStore{GlobalSystemSettings: &db.TestMockGlobalSystemSettingsStore{}}

	req := httptest.NewRequest(http.MethodPut, "/api/settings/global_system", bytes.NewReader([]byte(`not-json`)))
	rec := httptest.NewRecorder()
	HandleGlobalSystemPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleGlobalSystemPutRejectsInvalidPort(t *testing.T) {
	store := &db.DataStore{GlobalSystemSettings: &db.TestMockGlobalSystemSettingsStore{}}

	body, _ := json.Marshal(GlobalSystemPutRequest{DeviceControllerPort: intPtr(70000)})
	req := httptest.NewRequest(http.MethodPut, "/api/settings/global_system", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	HandleGlobalSystemPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleGlobalSystemDeleteClearsOverrides(t *testing.T) {
	deleted := false
	store := &db.DataStore{
		GlobalSystemSettings: &db.TestMockGlobalSystemSettingsStore{
			DeleteGlobalSystemSettingsFunc: func() error {
				deleted = true
				return nil
			},
		},
	}

	req := httptest.NewRequest(http.MethodDelete, "/api/settings/global_system", nil)
	rec := httptest.NewRecorder()
	HandleGlobalSystemDelete(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if !deleted {
		t.Errorf("expected DeleteGlobalSystemSettings to be called")
	}
}

func strPtr(v string) *string { return &v }

func TestHandleGlobalSystemPutPreservesOmittedFields(t *testing.T) {
	existingEndpoint := "controller.example.org"
	existingRepoURL := "https://repo.example.org:8444"
	var upserted types.GlobalSystemSettings
	store := &db.DataStore{
		GlobalSystemSettings: &db.TestMockGlobalSystemSettingsStore{
			GetGlobalSystemSettingsFunc: func() (types.GlobalSystemSettings, error) {
				return types.GlobalSystemSettings{
					DeviceControllerEndpoint: &existingEndpoint,
					RepoURL:                  &existingRepoURL,
				}, nil
			},
			UpsertGlobalSystemSettingsFunc: func(fields types.GlobalSystemSettings) (types.GlobalSystemSettings, error) {
				upserted = fields
				return fields, nil
			},
		},
	}

	// The APK Repository page sends only its own fields - every other field
	// (endpoint, port, repo_url) must be preserved, not nulled out.
	body := []byte(`{"repo_mirror":"codeberg"}`)
	req := httptest.NewRequest(http.MethodPut, "/api/settings/global_system", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	HandleGlobalSystemPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if upserted.DeviceControllerEndpoint == nil || *upserted.DeviceControllerEndpoint != existingEndpoint {
		t.Errorf("omitted device_controller_endpoint must be preserved, got %+v", upserted)
	}
	if upserted.RepoURL == nil || *upserted.RepoURL != existingRepoURL {
		t.Errorf("omitted repo_url must be preserved, got %+v", upserted)
	}
	if upserted.RepoMirror == nil || *upserted.RepoMirror != "codeberg" {
		t.Errorf("expected repo_mirror to be set, got %+v", upserted)
	}
}

func TestHandleGlobalSystemPutExplicitNullClearsRepoURL(t *testing.T) {
	existing := "https://repo.example.org:8444"
	var upserted types.GlobalSystemSettings
	store := &db.DataStore{
		GlobalSystemSettings: &db.TestMockGlobalSystemSettingsStore{
			GetGlobalSystemSettingsFunc: func() (types.GlobalSystemSettings, error) {
				return types.GlobalSystemSettings{RepoURL: &existing}, nil
			},
			UpsertGlobalSystemSettingsFunc: func(fields types.GlobalSystemSettings) (types.GlobalSystemSettings, error) {
				upserted = fields
				return fields, nil
			},
		},
	}

	body := []byte(`{"repo_url":null}`)
	req := httptest.NewRequest(http.MethodPut, "/api/settings/global_system", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	HandleGlobalSystemPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if upserted.RepoURL != nil {
		t.Errorf("expected an explicit null to clear repo_url, got %+v", upserted)
	}
}

func TestHandleGlobalSystemPutRejectsInvalidRepoMirror(t *testing.T) {
	store := &db.DataStore{GlobalSystemSettings: &db.TestMockGlobalSystemSettingsStore{}}

	body := []byte(`{"repo_mirror":"gitlab"}`)
	req := httptest.NewRequest(http.MethodPut, "/api/settings/global_system", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	HandleGlobalSystemPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleGlobalSystemGetReportsRepoValues(t *testing.T) {
	store := &db.DataStore{
		GlobalSystemSettings: &db.TestMockGlobalSystemSettingsStore{
			GetGlobalSystemSettingsFunc: func() (types.GlobalSystemSettings, error) {
				return types.GlobalSystemSettings{}, db.ErrNotFound
			},
			ResolveEffectiveGlobalSystemSettingsFunc: func() (types.EffectiveGlobalSystemSettings, error) {
				return types.EffectiveGlobalSystemSettings{
					DeviceControllerEndpoint: "controller.example.org",
					DeviceControllerPort:     8883,
					RepoMirror:               "codeberg",
					RepoURL:                  "https://codeberg.org/OXL/openwrt-controller/raw/branch/latest/apk",
					RepoSigningPubkeyB64:     "c2lnbmluZy1rZXk=",
				}, nil
			},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/settings/global_system", nil)
	rec := httptest.NewRecorder()
	HandleGlobalSystemGet(store)(rec, req)

	var resp GlobalSystemGetResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.EffectiveRepoMirror != "codeberg" || resp.EffectiveRepoSigningPubkeyB64 != "c2lnbmluZy1rZXk=" {
		t.Errorf("unexpected repo values: %+v", resp)
	}
	if len(resp.RepoMirrorOptions) != len(config.AvailableRepoMirrors()) {
		t.Errorf("expected the mirror options to be reported, got %v", resp.RepoMirrorOptions)
	}
}
