package device

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"controller/internal/db"
	"controller/internal/httputil"
	"controller/internal/types"
)

// HandleListPackages returns a device's last-recorded installed apk-package
// inventory (see monitor.TypeInstalledPackages / device_packages). The WebUI's
// package-upgrade section reads from it. A device that hasn't reported yet
// yields an empty list.
func HandleListPackages(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid device id", http.StatusBadRequest)
			return
		}

		if _, err := store.Device.GetDeviceByID(id); err != nil {
			if err == db.ErrNotFound {
				http.Error(w, "Device not found", http.StatusNotFound)
				return
			}
			slog.Error("failed to load device for its packages", "device_id", id, "error", err)
			http.Error(w, "Failed to list packages", http.StatusInternalServerError)
			return
		}

		pkgs, err := store.Packages.ListDevicePackages(id)
		if err != nil {
			slog.Error("failed to list packages", "device_id", id, "error", err)
			http.Error(w, "Failed to list packages", http.StatusInternalServerError)
			return
		}
		if pkgs == nil {
			pkgs = []types.DevicePackage{}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"packages": pkgs})
	}
}
