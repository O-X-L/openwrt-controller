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
	"controller/internal/types"
)

const (
	defaultTimeseriesRange = 24 * time.Hour
	maxTimeseriesPoints    = 1000
)

type timeseriesPoint struct {
	BucketStart time.Time                         `json:"bucket_start"`
	Partial     bool                              `json:"partial,omitempty"`
	Fields      map[string]monitor.FieldAggregate `json:"fields"`
}

type statTimeseriesResponse struct {
	MonitorType string            `json:"monitor_type"`
	GroupID     int               `json:"group_id"`
	Granularity string            `json:"granularity"`
	Points      []timeseriesPoint `json:"points"`
}

type deviceTimeseriesResponse struct {
	MonitorType string            `json:"monitor_type"`
	DeviceID    int               `json:"device_id"`
	Granularity string            `json:"granularity"`
	Points      []timeseriesPoint `json:"points"`
}

// timeseriesRange is a validated granularity + [from, to] window.
type timeseriesRange struct {
	granularity string
	tierIndex   int
	tier        statrollup.Tier
	from, to    time.Time
}

// checkTimeseriesTask writes the error response and returns false unless
// monitorType is one a timeseries can be built for.
func checkTimeseriesTask(w http.ResponseWriter, monitorType string) bool {
	if !monitor.IsValidType(monitorType) {
		http.Error(w, "Unknown monitoring task", http.StatusNotFound)
		return false
	}
	return true
}

// parseTimeseriesRange reads and validates ?granularity=, ?from= and ?to=
// (default: the last 24h), writing the error response and returning false
// if any is invalid or the range is too large for the granularity.
func parseTimeseriesRange(w http.ResponseWriter, r *http.Request) (timeseriesRange, bool) {
	granularity := r.URL.Query().Get("granularity")
	tierIndex := statrollup.TierIndex(granularity)
	if tierIndex < 0 {
		http.Error(w, "Invalid granularity (expected one of: 5m, 1h, 1d)", http.StatusBadRequest)
		return timeseriesRange{}, false
	}
	tier := statrollup.Tiers[tierIndex]

	to := time.Now().UTC()
	if raw := r.URL.Query().Get("to"); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			http.Error(w, "Invalid to (expected RFC3339)", http.StatusBadRequest)
			return timeseriesRange{}, false
		}
		to = parsed.UTC()
	}
	from := to.Add(-defaultTimeseriesRange)
	if raw := r.URL.Query().Get("from"); raw != "" {
		parsed, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			http.Error(w, "Invalid from (expected RFC3339)", http.StatusBadRequest)
			return timeseriesRange{}, false
		}
		from = parsed.UTC()
	}
	if !from.Before(to) {
		http.Error(w, "Invalid range: from must be before to", http.StatusBadRequest)
		return timeseriesRange{}, false
	}
	if to.Sub(from)/tier.Duration > maxTimeseriesPoints {
		http.Error(w, "Requested range is too large for this granularity", http.StatusBadRequest)
		return timeseriesRange{}, false
	}
	return timeseriesRange{granularity: granularity, tierIndex: tierIndex, tier: tier, from: from, to: to}, true
}

// buildTimeseriesPoints is the rollup read shared by the group and the device
// endpoint: the requested tier's already-closed buckets in range come from
// one bulk call, combined across deviceIDs and grouped by bucket_start; the
// remaining tail (normally at most one bucket wide) is resolved by
// statrollup.ResolveWindow, which recurses through progressively finer tiers
// - and finally raw stats - for whatever part of that gap has itself already
// closed, and is returned as exactly one extra point marked "partial" so the
// caller can render it distinctly from a complete bucket.
func buildTimeseriesPoints(store *db.DataStore, deviceIDs []int, cores map[int]int, monitorType string, rng timeseriesRange) ([]timeseriesPoint, error) {
	lastClosed := time.Now().UTC().Truncate(rng.tier.Duration)

	points := []timeseriesPoint{}

	closedEnd := rng.to
	if lastClosed.Before(closedEnd) {
		closedEnd = lastClosed
	}
	if rng.from.Before(closedEnd) {
		rows, err := store.StatRollup.GetRollupsForDevicesInRange(deviceIDs, monitorType, rng.granularity, rng.from, closedEnd)
		if err != nil {
			return nil, err
		}

		byBucket := map[time.Time][]map[string]monitor.FieldAcc{}
		for _, row := range rows {
			acc, err := monitor.ParseFieldAccs(row.ValueJSON)
			if err != nil {
				return nil, err
			}
			if monitorType == monitor.TypeCPULoad {
				acc = monitor.WithCPUPercent(acc, cores[row.DeviceID])
			}
			byBucket[row.BucketStart] = append(byBucket[row.BucketStart], acc)
		}

		starts := make([]time.Time, 0, len(byBucket))
		for t := range byBucket {
			starts = append(starts, t)
		}
		sort.Slice(starts, func(i, j int) bool { return starts[i].Before(starts[j]) })

		for _, t := range starts {
			points = append(points, timeseriesPoint{BucketStart: t, Fields: monitor.ToFieldAggregatesWithTotal(byBucket[t])})
		}
	}

	tailStart := rng.from
	if lastClosed.After(tailStart) {
		tailStart = lastClosed
	}
	if tailStart.Before(rng.to) {
		tailAccs, err := resolveTail(store, deviceIDs, cores, monitorType, rng.tierIndex, tailStart, rng.to)
		if err != nil {
			return nil, err
		}
		if len(tailAccs) > 0 {
			points = append(points, timeseriesPoint{BucketStart: lastClosed, Partial: true, Fields: monitor.ToFieldAggregatesWithTotal(tailAccs)})
		}
	}
	return points, nil
}

// resolveTail is statrollup.ResolveWindowPerDevice over the open bucket,
// returning one accumulator per device. For cpu-load each device's load
// averages are turned into percentages (load / cores x 100) before the
// caller combines them - per device, so each one's own core count is used.
func resolveTail(store *db.DataStore, deviceIDs []int, cores map[int]int, monitorType string, tierIndex int, from, to time.Time) ([]map[string]monitor.FieldAcc, error) {
	perDevice, err := statrollup.ResolveWindowPerDevice(store, deviceIDs, monitorType, tierIndex, from, to)
	if err != nil {
		return nil, err
	}
	accs := make([]map[string]monitor.FieldAcc, 0, len(perDevice))
	for id, acc := range perDevice {
		if monitorType == monitor.TypeCPULoad {
			acc = monitor.WithCPUPercent(acc, cores[id])
		}
		accs = append(accs, acc)
	}
	return accs, nil
}

// coresOf maps device id to its CPU core count (0 = not reported yet).
func coresOf(devices []types.Device) map[int]int {
	m := make(map[int]int, len(devices))
	for _, d := range devices {
		m[d.ID] = d.CPUCores
	}
	return m
}

// HandleGetTimeseries serves GET /api/stats_group/{id}/timeseries/{task}
// ?granularity=5m|1h|1d&from=...&to=... - a graph over time for group {id}
// (and every one of its sub-groups), backed by internal/statrollup's
// multi-tier cascading rollup. See buildTimeseriesPoints for how the points
// are assembled.
func HandleGetTimeseries(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		monitorType := r.PathValue("task")
		if !checkTimeseriesTask(w, monitorType) {
			return
		}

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
			http.Error(w, "Failed to get timeseries stats", http.StatusInternalServerError)
			return
		}

		groupIDs, err := store.Group.ListDescendantGroupIDs(groupID)
		if err != nil {
			slog.Error("failed to resolve group subtree", "group_id", groupID, "error", err)
			http.Error(w, "Failed to get timeseries stats", http.StatusInternalServerError)
			return
		}
		devices, err := store.Device.ListDevicesByGroups(groupIDs)
		if err != nil {
			slog.Error("failed to list devices", "group_id", groupID, "error", err)
			http.Error(w, "Failed to get timeseries stats", http.StatusInternalServerError)
			return
		}
		deviceIDs := make([]int, len(devices))
		for i, d := range devices {
			deviceIDs[i] = d.ID
		}

		points, err := buildTimeseriesPoints(store, deviceIDs, coresOf(devices), monitorType, rng)
		if err != nil {
			slog.Error("failed to build timeseries", "group_id", groupID, "monitor_type", monitorType, "granularity", rng.granularity, "error", err)
			http.Error(w, "Failed to get timeseries stats", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(statTimeseriesResponse{
			MonitorType: monitorType,
			GroupID:     groupID,
			Granularity: rng.granularity,
			Points:      points,
		})
	}
}

// HandleGetDeviceTimeseries serves GET /api/stats_device/{id}/timeseries/{task}
// ?granularity=5m|1h|1d&from=...&to=... - the same rolled-up graph data as the
// group endpoint, for one device on its own (the device detail page's charts
// over a longer range than the raw last-N samples cover).
func HandleGetDeviceTimeseries(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		monitorType := r.PathValue("task")
		if !checkTimeseriesTask(w, monitorType) {
			return
		}

		deviceID, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid device id", http.StatusBadRequest)
			return
		}

		rng, ok := parseTimeseriesRange(w, r)
		if !ok {
			return
		}

		device, err := store.Device.GetDeviceByID(deviceID)
		if errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Device not found", http.StatusNotFound)
			return
		} else if err != nil {
			slog.Error("failed to load device", "device_id", deviceID, "error", err)
			http.Error(w, "Failed to get timeseries stats", http.StatusInternalServerError)
			return
		}

		points, err := buildTimeseriesPoints(store, []int{deviceID}, coresOf([]types.Device{device}), monitorType, rng)
		if err != nil {
			slog.Error("failed to build timeseries", "device_id", deviceID, "monitor_type", monitorType, "granularity", rng.granularity, "error", err)
			http.Error(w, "Failed to get timeseries stats", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(deviceTimeseriesResponse{
			MonitorType: monitorType,
			DeviceID:    deviceID,
			Granularity: rng.granularity,
			Points:      points,
		})
	}
}
