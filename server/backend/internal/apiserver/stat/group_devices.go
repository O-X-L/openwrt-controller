package stat

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"controller/internal/db"
	"controller/internal/httputil"
	"controller/internal/monitor"
	"controller/internal/types"
)

// groupDeviceStatTasks are the monitoring types the per-device overview shows.
var groupDeviceStatTasks = []string{
	monitor.TypeCPULoad,
	monitor.TypeRAMUsage,
	monitor.TypeDiskUsageMain,
	monitor.TypeDiskUsageTmp,
}

type deviceStatValue struct {
	RecordedAt time.Time       `json:"recorded_at"`
	Value      json.RawMessage `json:"value"`
}

type groupDeviceRow struct {
	ID              int                        `json:"id"`
	Name            string                     `json:"name"`
	GroupID         int                        `json:"group_id"`
	Model           *string                    `json:"model,omitempty"`
	Online          bool                       `json:"online"`
	LastHeartbeatAt *time.Time                 `json:"last_heartbeat_at,omitempty"`
	CPUCores        int                        `json:"cpu_cores,omitempty"`
	Stats           map[string]deviceStatValue `json:"stats"`
}

type groupDevicesResponse struct {
	GroupID int              `json:"group_id"`
	Devices []groupDeviceRow `json:"devices"`
}

// HandleGetGroupDevices serves GET /api/stats_group/{id}/devices: every device
// of group {id} and of its sub-groups with its single most recent value of each
// monitoring type the overview shows (cpu-load, ram-usage, both disks) - the
// per-device counterpart to the aggregate endpoint, in one request (one batch
// query per type, not one per device). A device that has not reported a type
// yet simply has no entry for it. Sorted by name.
func HandleGetGroupDevices(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
			http.Error(w, "Failed to get device stats", http.StatusInternalServerError)
			return
		}

		groupIDs, err := store.Group.ListDescendantGroupIDs(groupID)
		if err != nil {
			slog.Error("failed to resolve group subtree", "group_id", groupID, "error", err)
			http.Error(w, "Failed to get device stats", http.StatusInternalServerError)
			return
		}
		devices, err := store.Device.ListDevicesByGroups(groupIDs)
		if err != nil {
			slog.Error("failed to list devices", "group_id", groupID, "error", err)
			http.Error(w, "Failed to get device stats", http.StatusInternalServerError)
			return
		}

		rows, err := buildGroupDeviceRows(store, devices)
		if err != nil {
			slog.Error("failed to build device stats", "group_id", groupID, "error", err)
			http.Error(w, "Failed to get device stats", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(groupDevicesResponse{GroupID: groupID, Devices: rows})
	}
}

// buildGroupDeviceRows builds the per-device overview for an already-resolved
// device list: each device's latest value per metric, in one batched query
// (GetLastStatsForDevicesForTypes). Sorted by name.
func buildGroupDeviceRows(store *db.DataStore, devices []types.Device) ([]groupDeviceRow, error) {
	rows := make([]groupDeviceRow, len(devices))
	index := make(map[int]int, len(devices))
	deviceIDs := make([]int, len(devices))
	for i, d := range devices {
		rows[i] = groupDeviceRow{
			ID: d.ID, Name: d.Name, GroupID: d.GroupID, Model: d.Model, Online: d.Online,
			LastHeartbeatAt: d.LastHeartbeatAt, CPUCores: d.CPUCores, Stats: map[string]deviceStatValue{},
		}
		index[d.ID] = i
		deviceIDs[i] = d.ID
	}

	stats, err := store.Stat.GetLastStatsForDevicesForTypes(deviceIDs, groupDeviceStatTasks)
	if err != nil {
		return nil, err
	}
	for _, s := range stats {
		if i, ok := index[s.DeviceID]; ok {
			rows[i].Stats[s.MonitorType] = deviceStatValue{RecordedAt: s.RecordedAt, Value: json.RawMessage(s.ValueJSON)}
		}
	}

	sort.SliceStable(rows, func(i, j int) bool {
		return strings.ToLower(rows[i].Name) < strings.ToLower(rows[j].Name)
	})
	return rows, nil
}
