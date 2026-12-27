package device

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"controller/internal/agent"
	"controller/internal/db"
	"controller/internal/deviceconfig"
	"controller/internal/firmware"
)

// HandleList returns every onboarded device (without any secret material).
func HandleList(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		devices, err := store.Device.ListDevices()
		if err != nil {
			slog.Error("failed to list devices", "error", err)
			http.Error(w, "Failed to list devices", http.StatusInternalServerError)
			return
		}

		attachStaticIPs(store, devices)
		attachWifiClientCounts(store, devices)
		attachActiveTasks(store, devices)

		renderer := deviceconfig.NewRenderer(store)
		for i := range devices {
			devices[i].ConfigStatus = renderer.Status(devices[i])
			devices[i].SSIDs = renderer.SSIDs(devices[i])
			devices[i].FirmwareStatus = string(firmware.ClassifyDevice(devices[i].FirmwareVersion))
			devices[i].AgentStatus = string(agent.Classify(devices[i].AgentVersion))
			devices[i].BootstrapStatus = string(agent.ClassifyBootstrap(devices[i].BootstrapVersion))
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(devices)
	}
}
