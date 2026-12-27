package stat

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sort"
	"time"

	"controller/internal/db"
	"controller/internal/httputil"
	"controller/internal/monitor"
	"controller/internal/statrollup"
)

// dashboardStatTasks are the monitor types the dashboard charts (network-load
// isn't graphed per group yet).
var dashboardStatTasks = []string{
	monitor.TypeCPULoad,
	monitor.TypeRAMUsage,
	monitor.TypeAgentMemory,
	monitor.TypeDiskUsageMain,
	monitor.TypeDiskUsageTmp,
}

type dashboardSeries struct {
	Points []timeseriesPoint `json:"points"`
}

type dashboardWifiSSID struct {
	Points []wifiSSIDBucket `json:"points"`
}

type dashboardResponse struct {
	GroupID     int                        `json:"group_id"`
	Granularity string                     `json:"granularity"`
	Series      map[string]dashboardSeries `json:"series"`
	WifiSSID    dashboardWifiSSID          `json:"wifi_ssid"`
	Devices     []groupDeviceRow           `json:"devices"`
}

// HandleGetDashboard serves GET /api/stats_group/{id}/dashboard?granularity=
// &from=&to=: every chart the dashboard renders in one request - the five
// metric series, per-SSID Wi-Fi data and the per-device overview - resolving
// the device set once and batching the per-metric reads.
func HandleGetDashboard(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		groupID, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid group id", http.StatusBadRequest)
			return
		}

		rng, ok := parseTimeseriesRange(w, r)
		if !ok {
			return
		}

		if _, err := store.Group.GetGroupByID(groupID); errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Group not found", http.StatusNotFound)
			return
		} else if err != nil {
			slog.Error("failed to load group", "group_id", groupID, "error", err)
			http.Error(w, "Failed to get dashboard stats", http.StatusInternalServerError)
			return
		}

		groupIDs, err := store.Group.ListDescendantGroupIDs(groupID)
		if err != nil {
			slog.Error("failed to resolve group subtree", "group_id", groupID, "error", err)
			http.Error(w, "Failed to get dashboard stats", http.StatusInternalServerError)
			return
		}
		devices, err := store.Device.ListDevicesByGroups(groupIDs)
		if err != nil {
			slog.Error("failed to list devices", "group_id", groupID, "error", err)
			http.Error(w, "Failed to get dashboard stats", http.StatusInternalServerError)
			return
		}
		deviceIDs := make([]int, len(devices))
		for i, d := range devices {
			deviceIDs[i] = d.ID
		}
		cores := coresOf(devices)

		series, err := buildDashboardSeries(store, deviceIDs, cores, rng)
		if err != nil {
			slog.Error("failed to build dashboard series", "group_id", groupID, "granularity", rng.granularity, "error", err)
			http.Error(w, "Failed to get dashboard stats", http.StatusInternalServerError)
			return
		}

		wifiPoints, err := buildWifiSSIDPoints(store, deviceIDs, rng)
		if err != nil {
			slog.Error("failed to build dashboard wifi ssid stats", "group_id", groupID, "error", err)
			http.Error(w, "Failed to get dashboard stats", http.StatusInternalServerError)
			return
		}

		rows, err := buildGroupDeviceRows(store, devices)
		if err != nil {
			slog.Error("failed to build dashboard device stats", "group_id", groupID, "error", err)
			http.Error(w, "Failed to get dashboard stats", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(dashboardResponse{
			GroupID:     groupID,
			Granularity: rng.granularity,
			Series:      series,
			WifiSSID:    dashboardWifiSSID{Points: wifiPoints},
			Devices:     rows,
		})
	}
}

// buildDashboardSeries builds every chart's points in one batched pass: closed
// buckets via GetRollupsForDevicesInRangeForTypes, the open tail via
// statrollup.ResolveWindowPerDeviceForTypes - instead of one query per metric.
func buildDashboardSeries(store *db.DataStore, deviceIDs []int, cores map[int]int, rng timeseriesRange) (map[string]dashboardSeries, error) {
	result := make(map[string]dashboardSeries, len(dashboardStatTasks))
	for _, t := range dashboardStatTasks {
		result[t] = dashboardSeries{Points: []timeseriesPoint{}}
	}

	lastClosed := time.Now().UTC().Truncate(rng.tier.Duration)

	closedEnd := rng.to
	if lastClosed.Before(closedEnd) {
		closedEnd = lastClosed
	}
	if rng.from.Before(closedEnd) {
		rows, err := store.StatRollup.GetRollupsForDevicesInRangeForTypes(deviceIDs, dashboardStatTasks, rng.granularity, rng.from, closedEnd)
		if err != nil {
			return nil, err
		}

		byType := map[string]map[time.Time][]map[string]monitor.FieldAcc{}
		for _, row := range rows {
			acc, err := monitor.ParseFieldAccs(row.ValueJSON)
			if err != nil {
				return nil, err
			}
			if row.MonitorType == monitor.TypeCPULoad {
				acc = monitor.WithCPUPercent(acc, cores[row.DeviceID])
			}
			if byType[row.MonitorType] == nil {
				byType[row.MonitorType] = map[time.Time][]map[string]monitor.FieldAcc{}
			}
			byType[row.MonitorType][row.BucketStart] = append(byType[row.MonitorType][row.BucketStart], acc)
		}

		for t, byBucket := range byType {
			starts := make([]time.Time, 0, len(byBucket))
			for s := range byBucket {
				starts = append(starts, s)
			}
			sort.Slice(starts, func(i, j int) bool { return starts[i].Before(starts[j]) })

			points := make([]timeseriesPoint, 0, len(starts))
			for _, s := range starts {
				points = append(points, timeseriesPoint{BucketStart: s, Fields: monitor.ToFieldAggregatesWithTotal(byBucket[s])})
			}
			result[t] = dashboardSeries{Points: points}
		}
	}

	tailStart := rng.from
	if lastClosed.After(tailStart) {
		tailStart = lastClosed
	}
	if tailStart.Before(rng.to) {
		perTypePerDevice, err := statrollup.ResolveWindowPerDeviceForTypes(store, deviceIDs, dashboardStatTasks, rng.tierIndex, tailStart, rng.to)
		if err != nil {
			return nil, err
		}
		for t, perDevice := range perTypePerDevice {
			accs := make([]map[string]monitor.FieldAcc, 0, len(perDevice))
			for id, acc := range perDevice {
				if t == monitor.TypeCPULoad {
					acc = monitor.WithCPUPercent(acc, cores[id])
				}
				accs = append(accs, acc)
			}
			if len(accs) > 0 {
				d := result[t]
				d.Points = append(d.Points, timeseriesPoint{BucketStart: lastClosed, Partial: true, Fields: monitor.ToFieldAggregatesWithTotal(accs)})
				result[t] = d
			}
		}
	}
	return result, nil
}
