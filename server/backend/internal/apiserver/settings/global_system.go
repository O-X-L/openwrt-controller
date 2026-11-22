package settings

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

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
}

type GlobalSystemPutRequest struct {
	// DeviceOnboardingPassphrase is the one exception to this struct's
	// otherwise-uniform "omitted key -> nil -> fall back to the env var"
	// rule - see HandleGlobalSystemPut's doc comment for why, and
	// putRequestPassphrase for how "the key was omitted entirely" is
	// actually detected (this field alone can't tell that apart from an
	// explicit `null`).
	DeviceOnboardingPassphrase *string `json:"device_onboarding_passphrase" validate:"omitempty,min=1"`
	// DeviceControllerEndpoint/Port: nil (the JSON key omitted or
	// explicitly null) means "fall back to the corresponding env var" - a
	// present value always overrides it. See db.GlobalSystemSettingsStore.
	// UpsertGlobalSystemSettings.
	DeviceControllerEndpoint *string `json:"device_controller_endpoint" validate:"omitempty,min=1"`
	DeviceControllerPort     *int    `json:"device_controller_port" validate:"omitempty,min=1,max=65535"`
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
		})
	}
}

// HandleGlobalSystemPut is a full-replace, not a partial patch - see
// settings.HandleGeneralPut's doc comment for the convention this follows:
// an omitted field reverts to nil (fall back to the env var), not "leave
// whatever was there before." DeviceOnboardingPassphrase is the deliberate
// exception (see putRequestPassphrase): it's the one secret field in this
// whole settings system, GET never echoes it back
// (types.GlobalSystemSettings' `json:"-"`), so the WebUI has no value to
// resend if it wants to leave the passphrase alone while changing something
// else. Omitting that one key specifically means "leave whatever's
// currently stored untouched" instead of "clear it" - sending an explicit
// `"device_onboarding_passphrase": null` still clears it, same as every
// other field.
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

		passphrase, err := putRequestPassphrase(body, req.DeviceOnboardingPassphrase, store)
		if err != nil {
			slog.Error("failed to resolve existing passphrase", "error", err)
			http.Error(w, "Failed to update settings", http.StatusInternalServerError)
			return
		}

		gs, err := store.GlobalSystemSettings.UpsertGlobalSystemSettings(types.GlobalSystemSettings{
			DeviceOnboardingPassphrase: passphrase,
			DeviceControllerEndpoint:   req.DeviceControllerEndpoint,
			DeviceControllerPort:       req.DeviceControllerPort,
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

// putRequestPassphrase resolves what DeviceOnboardingPassphrase should
// actually be written: decoding the raw request body into
// GlobalSystemPutRequest alone can't tell "the key was omitted" apart from
// "the key was explicitly sent as null" (both decode to a nil *string) -
// only a second, map-shaped decode of the same body can. If the key is
// present (null or a value), the already-decoded req field is authoritative
// (explicit null clears it, a string overrides it, matching every other
// field here). If it's genuinely absent, the existing DB row's own value is
// carried forward unchanged - a no-op DB row lookup already covered by
// db.ErrNotFound meaning "no overrides at all yet" (nil passphrase either
// way).
func putRequestPassphrase(body []byte, decoded *string, store *db.DataStore) (*string, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	if _, present := raw["device_onboarding_passphrase"]; present {
		return decoded, nil
	}

	existing, err := store.GlobalSystemSettings.GetGlobalSystemSettings()
	if errors.Is(err, db.ErrNotFound) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return existing.DeviceOnboardingPassphrase, nil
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
