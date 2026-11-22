// Package stat serves the per-device monitoring-stats read API - the
// non-aggregated half of Vision.md's "There should be an API that returns
// aggregated & minimized stats that can be visualized by the client-side
// JS" (the aggregated half is Roadmap.md's B9, not built yet).
package stat

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"controller/internal/db"
	"controller/internal/httputil"
	"controller/internal/monitor"
)

const (
	defaultLastN = 10
	maxLastN     = 500
)

// HandleGetLast serves GET /api/stats_device/{id}/last/{task}: the last N recorded
// values of one monitoring-task (internal/monitor.Tasks' Type values, e.g.
// "cpu-load") for one device, most-recent first. N defaults to 10 and is
// capped at 500 via the optional "?n=" query param.
func HandleGetLast(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		monitorType := r.PathValue("task")
		if !monitor.IsValidType(monitorType) {
			http.Error(w, "Unknown monitoring task", http.StatusNotFound)
			return
		}

		deviceID, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid device id", http.StatusBadRequest)
			return
		}

		n := defaultLastN
		if raw := r.URL.Query().Get("n"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed <= 0 {
				http.Error(w, "Invalid n", http.StatusBadRequest)
				return
			}
			n = parsed
		}
		if n > maxLastN {
			n = maxLastN
		}

		if _, err := store.Device.GetDeviceByID(deviceID); errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Device not found", http.StatusNotFound)
			return
		} else if err != nil {
			slog.Error("failed to load device", "device_id", deviceID, "error", err)
			http.Error(w, "Failed to get stats", http.StatusInternalServerError)
			return
		}

		stats, err := store.Stat.GetLastStats(deviceID, monitorType, n)
		if err != nil {
			slog.Error("failed to get stats", "device_id", deviceID, "monitor_type", monitorType, "error", err)
			http.Error(w, "Failed to get stats", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(stats)
	}
}
