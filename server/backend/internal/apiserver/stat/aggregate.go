package stat

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"controller/internal/db"
	"controller/internal/httputil"
	"controller/internal/monitor"
	"controller/internal/types"
)

type statAggregateResponse struct {
	MonitorType string                            `json:"monitor_type"`
	GroupID     int                               `json:"group_id"`
	DeviceCount int                               `json:"device_count"`
	Fields      map[string]monitor.FieldAggregate `json:"fields"`
}

// aggregateLatest combines every device's latest value. cpu-load goes
// device by device so each one's load averages can also be expressed as a
// percentage of its own capacity (monitor.WithCPUPercent) before they are
// combined; every other type accumulates all values at once.
func aggregateLatest(stats []types.Stat, monitorType string, cores map[int]int) (map[string]monitor.FieldAcc, error) {
	if monitorType != monitor.TypeCPULoad {
		values := make([]string, len(stats))
		for i, s := range stats {
			values[i] = s.ValueJSON
		}
		return monitor.AccumulateRawValues(values)
	}
	perDevice := make([]map[string]monitor.FieldAcc, 0, len(stats))
	for _, s := range stats {
		acc, err := monitor.AccumulateRawValues([]string{s.ValueJSON})
		if err != nil {
			return nil, err
		}
		perDevice = append(perDevice, monitor.WithCPUPercent(acc, cores[s.DeviceID]))
	}
	return monitor.CombineFieldAccs(perDevice), nil
}

// HandleGetAggregate serves GET /api/stats_group/{id}/aggregate/{task}: avg/min/
// max/count per numeric field of one monitoring type, computed from every
// device's single most recent raw value across group {id} and every one of
// its sub-groups. Zero staleness (unlike HandleGetTimeseries's rollup-based
// history, this always reads the live stats table) - meant for a "right
// now" dashboard tile, not a graph over time.
func HandleGetAggregate(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		monitorType := r.PathValue("task")
		if !monitor.IsValidType(monitorType) {
			http.Error(w, "Unknown monitoring task", http.StatusNotFound)
			return
		}

		groupID, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid group id", http.StatusBadRequest)
			return
		}
		if _, err := store.Group.GetGroupByID(groupID); errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Group not found", http.StatusNotFound)
			return
		} else if err != nil {
			slog.Error("failed to load group", "group_id", groupID, "error", err)
			http.Error(w, "Failed to get aggregate stats", http.StatusInternalServerError)
			return
		}

		groupIDs, err := store.Group.ListDescendantGroupIDs(groupID)
		if err != nil {
			slog.Error("failed to resolve group subtree", "group_id", groupID, "error", err)
			http.Error(w, "Failed to get aggregate stats", http.StatusInternalServerError)
			return
		}
		devices, err := store.Device.ListDevicesByGroups(groupIDs)
		if err != nil {
			slog.Error("failed to list devices", "group_id", groupID, "error", err)
			http.Error(w, "Failed to get aggregate stats", http.StatusInternalServerError)
			return
		}

		deviceIDs := make([]int, len(devices))
		for i, d := range devices {
			deviceIDs[i] = d.ID
		}
		stats, err := store.Stat.GetLastStatsForDevices(deviceIDs, monitorType)
		if err != nil {
			slog.Error("failed to get stats", "group_id", groupID, "monitor_type", monitorType, "error", err)
			http.Error(w, "Failed to get aggregate stats", http.StatusInternalServerError)
			return
		}

		accs, err := aggregateLatest(stats, monitorType, coresOf(devices))
		if err != nil {
			slog.Error("failed to aggregate stats", "group_id", groupID, "monitor_type", monitorType, "error", err)
			http.Error(w, "Failed to get aggregate stats", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(statAggregateResponse{
			MonitorType: monitorType,
			GroupID:     groupID,
			DeviceCount: len(devices),
			Fields:      monitor.ToFieldAggregates(accs),
		})
	}
}
