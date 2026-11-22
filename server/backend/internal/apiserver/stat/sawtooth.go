package stat

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"controller/internal/db"
	"controller/internal/httputil"
	"controller/internal/types"
)

type sawtoothPoint struct {
	Value      float64   `json:"value"`
	RecordedAt time.Time `json:"recorded_at"`
}

type sawtoothResponse struct {
	DeviceID   int             `json:"device_id"`
	MetricType string          `json:"metric_type"`
	Points     []sawtoothPoint `json:"points"`
}

// HandleGetSawtooth serves GET /api/stats_device/{id}/sawtooth/{metric}: the
// compressed turning-point history of a sawtooth series (types.StatSawtooth -
// currently only "uptime") for one device, oldest first. No rollup or time
// range: the series is already O(reboots), so the whole history is returned.
func HandleGetSawtooth(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		deviceID, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid device id", http.StatusBadRequest)
			return
		}
		metric := r.PathValue("metric")
		if metric != types.SawtoothMetricUptime {
			http.Error(w, "Unknown sawtooth metric", http.StatusNotFound)
			return
		}

		if _, err := store.Device.GetDeviceByID(deviceID); errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Device not found", http.StatusNotFound)
			return
		} else if err != nil {
			slog.Error("failed to load device", "device_id", deviceID, "error", err)
			http.Error(w, "Failed to get sawtooth stats", http.StatusInternalServerError)
			return
		}

		rows, err := store.Sawtooth.List(deviceID, metric)
		if err != nil {
			slog.Error("failed to list sawtooth stats", "device_id", deviceID, "metric", metric, "error", err)
			http.Error(w, "Failed to get sawtooth stats", http.StatusInternalServerError)
			return
		}

		points := make([]sawtoothPoint, len(rows))
		for i, row := range rows {
			points[i] = sawtoothPoint{Value: row.Value, RecordedAt: row.RecordedAt}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(sawtoothResponse{DeviceID: deviceID, MetricType: metric, Points: points})
	}
}
