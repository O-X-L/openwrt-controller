package device

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-playground/validator/v10"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/onboarding"
	"controller/internal/pki"
	"controller/internal/types"
	"controller/internal/util"
)

type CreateRequest struct {
	Name string `json:"name" validate:"required,max=255"`

	// GroupID is optional - an omitted group_id lands the device in the
	// auto-created "default" group (see db.GroupStore.GetDefaultGroup).
	GroupID *int `json:"group_id,omitempty" validate:"omitempty,min=1"`
}

// HandleCreate onboards a new device: generates its connect_id/connect_key,
// signs a client-certificate for it and returns the full onboarding command
// described in Design.md's "Client-Side" section. The connect_key and
// client-key are only ever returned here, right after creation.
func HandleCreate(store *db.DataStore, v *validator.Validate, ca *pki.CA, clientCertDir, rootCACertPEM string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req CreateRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		// Names are trimmed before validation so a whitespace-only name is
		// rejected (validate:"required" only rejects the empty string) and a
		// padded one is stored clean - see Device.Name's doc comment.
		req.Name = strings.TrimSpace(req.Name)
		if err := v.Struct(req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		groupID, err := resolveGroupID(store, req.GroupID)
		if errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Invalid group_id", http.StatusBadRequest)
			return
		}
		if err != nil {
			slog.Error("failed to resolve group_id", "error", err)
			http.Error(w, "Failed to create device", http.StatusInternalServerError)
			return
		}

		connectID := util.GenerateConnectID()
		connectKey := util.GenerateConnectKey()

		connectKeyHash, err := util.Argon2HashSecret(connectKey)
		if err != nil {
			slog.Error("failed to hash connect_key", "error", err)
			http.Error(w, "Failed to create device", http.StatusInternalServerError)
			return
		}

		device, err := store.Device.AddDevice(req.Name, connectID, connectKeyHash, groupID)
		if err != nil {
			slog.Error("failed to add device", "error", err)
			http.Error(w, "Failed to create device", http.StatusInternalServerError)
			return
		}

		deviceCfg, err := onboarding.IssueDeviceConfig(
			ca, clientCertDir, connectID, connectKey, rootCACertPEM,
		)
		if err != nil {
			slog.Error("failed to issue device config", "connect_id", connectID, "error", err)
			http.Error(w, "Failed to create device", http.StatusInternalServerError)
			return
		}
		slog.Info("device onboarded", "device_id", device.ID, "connect_id", connectID, "ip", util.HostOnly(r.RemoteAddr))

		onboardingCommand, onboardingBlob, err := onboarding.BuildOnboarding(deviceCfg, store.GlobalSystemSettings)
		if err != nil {
			slog.Error("failed to build onboarding command", "connect_id", connectID, "error", err)
			http.Error(w, "Failed to create device", http.StatusInternalServerError)
			return
		}

		resp := struct {
			types.DeviceOnboarding
			OnboardingCommand string `json:"onboarding_command"`
			OnboardingBlob    string `json:"onboarding_blob"`
			RepoURLSet        bool   `json:"repo_url_set"`
		}{
			DeviceOnboarding: types.DeviceOnboarding{
				Device:     device,
				ConnectKey: connectKey,
				CACertPEM:  deviceCfg.CACertPEM,
				ClientCert: deviceCfg.ClientCert,
				ClientKey:  deviceCfg.ClientKey,
			},
			OnboardingCommand: onboardingCommand,
			OnboardingBlob:    onboardingBlob,
			RepoURLSet:        config.IsRepoURLSetViaEnv(),
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		json.NewEncoder(w).Encode(resp)
	}
}

// resolveGroupID returns the requested group's ID (validating it exists),
// or the "default" group's ID if none was requested.
func resolveGroupID(store *db.DataStore, requested *int) (int, error) {
	if requested == nil {
		g, err := store.Group.GetDefaultGroup()
		return g.ID, err
	}
	g, err := store.Group.GetGroupByID(*requested)
	return g.ID, err
}
