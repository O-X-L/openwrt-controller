package apiserver

import (
	"encoding/json"
	"log/slog"
	"net/http"

	firmwareinfo "controller/internal/firmware"
	"controller/internal/config/openwrt_models"
	"controller/internal/db"
)

// handleFirmwareInfo serves GET /api/firmware: the latest stable OpenWrt
// release the backend currently knows about - the "should-be" version the
// WebUI shows when describing a device's firmware status - plus the full list
// of available releases (newest first) the firmware registry offers when
// fetching an image. Latest is empty ("") and versions nil when no release has
// been fetched yet (e.g. the controller has no internet access).
func handleFirmwareInfo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"latest_stable": firmwareinfo.LatestStable(),
		"versions":      firmwareinfo.Versions(),
	})
}

// handleFirmwareModels serves GET /api/firmware-models: the models that have
// at least one onboarded device - what the WebUI's firmware-image registry
// offers when fetching/uploading an image. Deliberately not every supported
// model: the operator never needs to download firmware for a model they don't
// run. A device's model is only ever set to a supported one, but a model
// removed from the supported list since a device linked to it is filtered out
// here rather than offered (fetching it would fail anyway).
func handleFirmwareModels(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		models, err := store.Device.ListDeviceModels()
		if err != nil {
			slog.Error("failed to list device models", "error", err)
			http.Error(w, "Failed to list firmware models", http.StatusInternalServerError)
			return
		}

		out := make([]string, 0, len(models))
		for _, m := range models {
			if openwrt_models.IsSupported(m) {
				out = append(out, m)
			}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(out)
	}
}
