package settings

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-playground/validator/v10"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/onboarding"
	"controller/internal/types"
)

// GlobalSystemGetResponse is HandleGlobalSystemGet's response: the raw
// per-field overrides (types.GlobalSystemSettings - DeviceOnboardingPassphrase
// itself stays excluded from JSON there, same as every other secret in this
// codebase) plus computed fields the WebUI needs to warn an operator before
// they hit a failed onboarding attempt, without ever exposing the
// passphrase's actual value:
//
//   - DeviceOnboardingPassphraseSet: whether the effective passphrase (DB
//     override or its env var fallback) is non-empty.
//   - EffectiveDeviceControllerEndpoint/Port: the resolved values actually
//     used (neither is secret) - lets the WebUI show what a device would be
//     told to connect to even when no DB override exists (e.g. still on the
//     hardcoded dev default).
//   - OnboardingBlocked: mirrors onboarding.RequiredSettingsMissing exactly -
//     true means the next onboarding attempt will fail outright.
//   - DeviceControllerEndpointEnvSet/PortEnvSet/PassphraseEnvSet: whether the
//     operator actually configured the corresponding env var (as opposed to
//     GetDeviceControllerEndpoint/Port's hardcoded default) - the WebUI locks
//     a field read-only once one of these is true, since the env var always
//     wins over a DB override for that field now (db.
//     GlobalSystemSettingsStore.ResolveEffectiveGlobalSystemSettings) - a DB
//     override created on top of it would just have no effect at all while
//     looking like it did.
type GlobalSystemGetResponse struct {
	types.GlobalSystemSettings
	DeviceOnboardingPassphraseSet     bool   `json:"device_onboarding_passphrase_set"`
	EffectiveDeviceControllerEndpoint string `json:"effective_device_controller_endpoint"`
	EffectiveDeviceControllerPort     int    `json:"effective_device_controller_port"`
	OnboardingBlocked                 bool   `json:"onboarding_blocked"`
	DeviceControllerEndpointEnvSet    bool   `json:"device_controller_endpoint_env_set"`
	DeviceControllerPortEnvSet        bool   `json:"device_controller_port_env_set"`
	DeviceOnboardingPassphraseEnvSet  bool   `json:"device_onboarding_passphrase_env_set"`

	// The apk-repository settings (see types.GlobalSystemSettings' repo_*
	// fields): effective values the onboarding command actually uses, the
	// env-set flags the WebUI uses to lock a field read-only, and the list of
	// public-mirror options its dropdown renders.
	EffectiveRepoMirror           string   `json:"effective_repo_mirror"`
	EffectiveRepoURL              string   `json:"effective_repo_url"`
	EffectiveRepoCAFile           string   `json:"effective_repo_ca_file"`
	EffectiveRepoSigningPubkeyB64 string   `json:"effective_repo_signing_pubkey"`
	RepoMirrorEnvSet              bool     `json:"repo_mirror_env_set"`
	RepoURLEnvSet                 bool     `json:"repo_url_env_set"`
	RepoCAFileEnvSet              bool     `json:"repo_ca_file_env_set"`
	RepoSigningPubkeyEnvSet       bool     `json:"repo_signing_pubkey_env_set"`
	RepoMirrorOptions             []string `json:"repo_mirror_options"`
}

type GlobalSystemPutRequest struct {
	// DeviceOnboardingPassphrase is a secret (see putRequestPassphrase): a
	// present value overrides it, an explicit null clears it, an omitted key
	// leaves whatever's stored untouched.
	DeviceOnboardingPassphrase *string `json:"device_onboarding_passphrase" validate:"omitempty,min=1"`
	// DeviceControllerEndpoint/Port: a present value overrides, null clears,
	// omitted leaves unchanged (see HandleGlobalSystemPut's doc comment).
	DeviceControllerEndpoint *string `json:"device_controller_endpoint" validate:"omitempty,min=1"`
	DeviceControllerPort     *int    `json:"device_controller_port" validate:"omitempty,min=1,max=65535"`

	// Apk-repository settings (OWC_REPO_MIRROR / OWC_REPO_URL /
	// OWC_REPO_CA_FILE / OWC_REPO_SIGNING_PUBKEY as DB overrides) - same
	// present/null/omitted contract as the fields above.
	RepoMirror           *string `json:"repo_mirror" validate:"omitempty,oneof=github codeberg"`
	RepoURL              *string `json:"repo_url" validate:"omitempty,min=1"`
	RepoCAFile           *string `json:"repo_ca_file" validate:"omitempty,min=1"`
	RepoSigningPubkeyB64 *string `json:"repo_signing_pubkey" validate:"omitempty,min=1"`
}

// HandleGlobalSystemGet returns the controller's own raw global-system
// overrides - never a 404 for "no overrides set" (an expected steady state,
// not a missing resource - see types.GlobalSystemSettings' doc comment on
// what a nil field falls back to): no row yet gets a synthesized all-nil
// object back instead, matching settings.HandleGeneralGet's convention.
func HandleGlobalSystemGet(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		gs, err := store.GlobalSystemSettings.GetGlobalSystemSettings()
		if errors.Is(err, db.ErrNotFound) {
			gs = types.GlobalSystemSettings{}
		} else if err != nil {
			slog.Error("failed to get global system settings", "error", err)
			http.Error(w, "Failed to get settings", http.StatusInternalServerError)
			return
		}

		effective, err := store.GlobalSystemSettings.ResolveEffectiveGlobalSystemSettings()
		if err != nil {
			slog.Error("failed to resolve effective global system settings", "error", err)
			http.Error(w, "Failed to get settings", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(GlobalSystemGetResponse{
			GlobalSystemSettings:              gs,
			DeviceOnboardingPassphraseSet:     effective.DeviceOnboardingPassphrase != "",
			EffectiveDeviceControllerEndpoint: effective.DeviceControllerEndpoint,
			EffectiveDeviceControllerPort:     effective.DeviceControllerPort,
			OnboardingBlocked:                 onboarding.RequiredSettingsMissing(effective),
			DeviceControllerEndpointEnvSet:    config.IsDeviceControllerEndpointSetViaEnv(),
			DeviceControllerPortEnvSet:        config.IsDeviceControllerPortSetViaEnv(),
			DeviceOnboardingPassphraseEnvSet:  config.IsDeviceOnboardingPassphraseSetViaEnv(),
			EffectiveRepoMirror:               effective.RepoMirror,
			EffectiveRepoURL:                  effective.RepoURL,
			EffectiveRepoCAFile:               effective.RepoCAFile,
			EffectiveRepoSigningPubkeyB64:     effective.RepoSigningPubkeyB64,
			RepoMirrorEnvSet:                  config.IsRepoMirrorSetViaEnv(),
			RepoURLEnvSet:                     config.IsRepoURLSetViaEnv(),
			RepoCAFileEnvSet:                  config.IsRepoCAFileSetViaEnv(),
			RepoSigningPubkeyEnvSet:           config.IsRepoSigningPubkeySetViaEnv(),
			RepoMirrorOptions:                 config.AvailableRepoMirrors(),
		})
	}
}

// HandleGlobalSystemPut persists the controller's global-system settings. The
// contract per field: a present key with a value overrides, a present key with
// an explicit null clears (falls back to the env var), and an omitted key
// leaves whatever's already stored untouched. This "omit = preserve" rule is
// deliberate - unlike settings.HandleGeneralPut's full-replace convention -
// because the GET response and the PUT body serve two different pages (General
// and APK Repository) that each only touch their own fields; full-replace here
// would let one page silently null out the other's overrides. The one secret
// field, DeviceOnboardingPassphrase, is a natural fit for the same rule (GET
// never echoes it, so the WebUI has no value to resend when it means to leave
// it alone).
func HandleGlobalSystemPut(store *db.DataStore, v *validator.Validate) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		var req GlobalSystemPutRequest
		if err := json.Unmarshal(body, &req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		if err := v.Struct(req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		existing, err := store.GlobalSystemSettings.GetGlobalSystemSettings()
		if errors.Is(err, db.ErrNotFound) {
			existing = types.GlobalSystemSettings{}
		} else if err != nil {
			slog.Error("failed to resolve existing global system settings", "error", err)
			http.Error(w, "Failed to update settings", http.StatusInternalServerError)
			return
		}

		// Which keys the request body actually contained, so a field can tell
		// "omitted" (preserve) apart from an explicit null (clear).
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(body, &raw); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		gs, err := store.GlobalSystemSettings.UpsertGlobalSystemSettings(types.GlobalSystemSettings{
			DeviceOnboardingPassphrase: pickField(raw, "device_onboarding_passphrase", req.DeviceOnboardingPassphrase, existing.DeviceOnboardingPassphrase),
			DeviceControllerEndpoint:   pickField(raw, "device_controller_endpoint", req.DeviceControllerEndpoint, existing.DeviceControllerEndpoint),
			DeviceControllerPort:       pickField(raw, "device_controller_port", req.DeviceControllerPort, existing.DeviceControllerPort),
			RepoMirror:                 pickField(raw, "repo_mirror", normalizeRepoMirror(req.RepoMirror), existing.RepoMirror),
			RepoURL:                    pickField(raw, "repo_url", req.RepoURL, existing.RepoURL),
			RepoCAFile:                 pickField(raw, "repo_ca_file", req.RepoCAFile, existing.RepoCAFile),
			RepoSigningPubkeyB64:       pickField(raw, "repo_signing_pubkey", req.RepoSigningPubkeyB64, existing.RepoSigningPubkeyB64),
		})
		if err != nil {
			slog.Error("failed to upsert global system settings", "error", err)
			http.Error(w, "Failed to update settings", http.StatusInternalServerError)
			return
		}
		slog.Info("global system settings updated")

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(gs)
	}
}

// pickField resolves what a single settings field should be written as: the
// decoded value when the request body contained that key (an explicit null is
// preserved as nil = clear), else the existing stored value (omitted = leave
// untouched).
func pickField[T any](raw map[string]json.RawMessage, key string, decoded, existing *T) *T {
	if _, present := raw[key]; present {
		return decoded
	}
	return existing
}

// normalizeRepoMirror lowercases/trims a repo-mirror value so the DB stores a
// canonical form ("github"/"codeberg"/"oxl.app") regardless of how it arrived. Nil stays
// nil (an explicit null = clear must survive).
func normalizeRepoMirror(v *string) *string {
	if v == nil {
		return nil
	}
	s := strings.ToLower(strings.TrimSpace(*v))
	return &s
}

// HandleGlobalSystemDelete clears every override - idempotent, see
// settings.HandleGeneralDelete's doc comment for why. Every field falls
// back to its env var afterwards.
func HandleGlobalSystemDelete(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := store.GlobalSystemSettings.DeleteGlobalSystemSettings(); err != nil {
			slog.Error("failed to delete global system settings", "error", err)
			http.Error(w, "Failed to clear settings", http.StatusInternalServerError)
			return
		}
		slog.Info("global system settings cleared")

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(types.MessageResponse{Message: "Settings cleared"})
	}
}
