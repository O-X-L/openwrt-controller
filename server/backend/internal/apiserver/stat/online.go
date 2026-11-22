package stat

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"controller/internal/db"
	"controller/internal/httputil"
)

// defaultOnlineHistoryRange is wider than defaultTimeseriesRange - this
// answers "was device X offline during window Y" for troubleshooting,
// which more often reaches back further than a stats graph's default view.
const defaultOnlineHistoryRange = 7 * 24 * time.Hour

type onlineHistoryResponse struct {
	DeviceID           int                   `json:"device_id"`
	Online             bool                  `json:"online"`
	LastOnlineChangeAt *time.Time            `json:"last_online_change_at,omitempty"`
	Transitions        []onlineHistoryPeriod `json:"transitions"`
}

type onlineHistoryPeriod struct {
	WentOfflineAt    time.Time  `json:"went_offline_at"`
	CameBackOnlineAt *time.Time `json:"came_back_online_at,omitempty"`
}

// HandleGetOnlineHistory serves GET /api/stats_device/{id}/timeseries/online
// ?from=...&to=... (both optional, RFC3339) - Roadmap.md's B11: the
// device's current online/offline state plus every offline period
// (types.OnlineTransition) overlapping the requested window, most recent
// window default 7 days. Device-based, unlike /api/stats_group/{id}/
// aggregate|timeseries/{task}'s group-based {id} - see this package's
// stats_device routes in apiserver/route.go for the split.
func HandleGetOnlineHistory(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		deviceID, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid device id", http.StatusBadRequest)
			return
		}

		to := time.Now().UTC()
		if raw := r.URL.Query().Get("to"); raw != "" {
			parsed, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				http.Error(w, "Invalid to (expected RFC3339)", http.StatusBadRequest)
				return
			}
			to = parsed.UTC()
		}
		from := to.Add(-defaultOnlineHistoryRange)
		if raw := r.URL.Query().Get("from"); raw != "" {
			parsed, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				http.Error(w, "Invalid from (expected RFC3339)", http.StatusBadRequest)
				return
			}
			from = parsed.UTC()
		}
		if !from.Before(to) {
			http.Error(w, "Invalid range: from must be before to", http.StatusBadRequest)
			return
		}

		device, err := store.Device.GetDeviceByID(deviceID)
		if errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Device not found", http.StatusNotFound)
			return
		} else if err != nil {
			slog.Error("failed to load device", "device_id", deviceID, "error", err)
			http.Error(w, "Failed to get online history", http.StatusInternalServerError)
			return
		}

		transitions, err := store.OnlineTransition.ListOnlineTransitions(deviceID, from, to)
		if err != nil {
			slog.Error("failed to list online transitions", "device_id", deviceID, "error", err)
			http.Error(w, "Failed to get online history", http.StatusInternalServerError)
			return
		}

		periods := make([]onlineHistoryPeriod, len(transitions))
		for i, t := range transitions {
			periods[i] = onlineHistoryPeriod{WentOfflineAt: t.WentOfflineAt, CameBackOnlineAt: t.CameBackOnlineAt}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(onlineHistoryResponse{
			DeviceID:           deviceID,
			Online:             device.Online,
			LastOnlineChangeAt: device.LastOnlineChangeAt,
			Transitions:        periods,
		})
	}
}
