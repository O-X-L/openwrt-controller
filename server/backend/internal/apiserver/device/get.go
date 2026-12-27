package device

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"controller/internal/agent"
	"controller/internal/db"
	"controller/internal/deviceconfig"
	"controller/internal/firmware"
	"controller/internal/httputil"
	"controller/internal/types"
)

// HandleGet returns a single device by its numeric ID.
func HandleGet(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid device id", http.StatusBadRequest)
			return
		}

		e, err := store.Device.GetDeviceByID(id)
		if errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Device not found", http.StatusNotFound)
			return
		}
		if err != nil {
			slog.Error("failed to get device", "device_id", id, "error", err)
			http.Error(w, "Failed to get device", http.StatusInternalServerError)
			return
		}

		withIPs := []types.Device{e}
		attachStaticIPs(store, withIPs)
		attachWifiClientCounts(store, withIPs)
		attachActiveTasks(store, withIPs)
		e = withIPs[0]
		renderer := deviceconfig.NewRenderer(store)
		e.ConfigStatus = renderer.Status(e)
		e.SSIDs = renderer.SSIDs(e)
		e.FirmwareStatus = string(firmware.ClassifyDevice(e.FirmwareVersion))
		e.AgentStatus = string(agent.Classify(e.AgentVersion))
		e.BootstrapStatus = string(agent.ClassifyBootstrap(e.BootstrapVersion))

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(e)
	}
}
