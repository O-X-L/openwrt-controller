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
)

// wifiSSIDSeries is one SSID×band's aggregate within a bucket.
type wifiSSIDSeries struct {
	SSID   string                 `json:"ssid"`
	Band   string                 `json:"band"`
	Count  monitor.FieldAggregate `json:"count"`
	Signal monitor.FieldAggregate `json:"signal"`
	Sum float64 `json:"sum"`
}

type wifiSSIDBucket struct {
	BucketStart time.Time        `json:"bucket_start"`
	SSIDs       []wifiSSIDSeries `json:"ssids"`
	// Total is the whole device (or group) aggregate across every SSID×band -
	// total clients + signal, derived from the same rows, so the old "Wireless
	// clients" / "signal quality" charts read the same source as the per-SSID
	// breakdown instead of the flat stats table.
	Total wifiSSIDTotal `json:"total"`
}

type wifiSSIDTotal struct {
	Count  monitor.FieldAggregate `json:"count"`
	Signal monitor.FieldAggregate `json:"signal"`
	// Sum is the total clients across all devices (and their SSIDs) in the
	// bucket - the group chart's "sum of clients across the group". Redundant
	// with Count.avg for a single device.
	Sum float64 `json:"sum"`
}

type wifiSSIDResponse struct {
	Granularity string           `json:"granularity"`
	DeviceID    int              `json:"device_id,omitempty"`
	GroupID     int              `json:"group_id,omitempty"`
	Points      []wifiSSIDBucket `json:"points"`
}

// buildWifiSSIDPoints reads the already-closed rollup buckets for the device
// set and combines them per (bucket, ssid, band) - a simple GROUP BY over the
// precomputed wifi_ssid_stats buckets, never a per-point scan of raw rows. The
// still-open bucket is intentionally omitted (no tail fill): the per-SSID
// series lags the live total by up to one bucket, and an SSID with no clients
// in a window simply has no bucket (it reads as "no line", not 0).
func buildWifiSSIDPoints(store *db.DataStore, deviceIDs []int, rng timeseriesRange) ([]wifiSSIDBucket, error) {
	lastClosed := time.Now().UTC().Truncate(rng.tier.Duration)

	closedEnd := rng.to
	if lastClosed.Before(closedEnd) {
		closedEnd = lastClosed
	}

	points := []wifiSSIDBucket{}
	if !rng.from.Before(closedEnd) {
		return points, nil
	}

	rows, err := store.WifiSSIDStat.GetWifiSSIDStatsForDevicesInRange(deviceIDs, rng.granularity, rng.from, closedEnd)
	if err != nil {
		return nil, err
	}

	type seriesKey struct {
		ssid string
		band string
	}
	byBucket := map[time.Time]map[seriesKey][]map[string]monitor.FieldAcc{}
	totalByBucket := map[time.Time][]map[string]monitor.FieldAcc{}
	for _, r := range rows {
		acc, err := monitor.ParseFieldAccs(r.ValueJSON)
		if err != nil {
			return nil, err
		}
		if r.SSID == "" {
			// the reserved per-device "total" row (see internal/wifistats)
			totalByBucket[r.BucketStart] = append(totalByBucket[r.BucketStart], acc)
			continue
		}
		if byBucket[r.BucketStart] == nil {
			byBucket[r.BucketStart] = map[seriesKey][]map[string]monitor.FieldAcc{}
		}
		k := seriesKey{ssid: r.SSID, band: r.Band}
		byBucket[r.BucketStart][k] = append(byBucket[r.BucketStart][k], acc)
	}

	starts := make([]time.Time, 0, len(byBucket)+len(totalByBucket))
	seen := map[time.Time]bool{}
	for t := range byBucket {
		starts = append(starts, t)
		seen[t] = true
	}
	for t := range totalByBucket {
		if !seen[t] {
			starts = append(starts, t)
		}
	}
	sort.Slice(starts, func(i, j int) bool { return starts[i].Before(starts[j]) })

	for _, t := range starts {
		bucket := wifiSSIDBucket{BucketStart: t, SSIDs: []wifiSSIDSeries{}}
		keys := make([]seriesKey, 0, len(byBucket[t]))
		for k := range byBucket[t] {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if keys[i].ssid != keys[j].ssid {
				return keys[i].ssid < keys[j].ssid
			}
			return keys[i].band < keys[j].band
		})
		for _, k := range keys {
			combined := monitor.CombineFieldAccs(byBucket[t][k])
			fields := monitor.ToFieldAggregates(combined)
			bucket.SSIDs = append(bucket.SSIDs, wifiSSIDSeries{
				SSID:   k.ssid,
				Band:   k.band,
				Count:  fields["count"],
				Signal: fields["signal"],
				Sum:    monitor.SumAcrossDevices(byBucket[t][k])["count"],
			})
		}
		total := monitor.ToFieldAggregates(monitor.CombineFieldAccs(totalByBucket[t]))
		bucket.Total = wifiSSIDTotal{
			Count:  total["count"],
			Signal: total["signal"],
			Sum:    monitor.SumAcrossDevices(totalByBucket[t])["count"],
		}
		points = append(points, bucket)
	}
	return points, nil
}

// HandleGetDeviceWifiSSID serves
// GET /api/stats_device/{id}/wifi_ssid?granularity=5m|1h|1d&from=...&to=...:
// one device's per-SSID×band client-count history (closed rollup buckets).
func HandleGetDeviceWifiSSID(store *db.DataStore) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
			http.Error(w, "Failed to get wifi SSID stats", http.StatusInternalServerError)
			return
		}

		points, err := buildWifiSSIDPoints(store, []int{device.ID}, rng)
		if err != nil {
			slog.Error("failed to build wifi SSID stats", "device_id", deviceID, "error", err)
			http.Error(w, "Failed to get wifi SSID stats", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(wifiSSIDResponse{Granularity: rng.granularity, DeviceID: deviceID, Points: points})
	}
}

// HandleGetGroupWifiSSID serves
// GET /api/stats_group/{id}/wifi_ssid?granularity=5m|1h|1d&from=...&to=...:
// the group's (and sub-groups') per-SSID×band client-count history, summed
// across devices.
func HandleGetGroupWifiSSID(store *db.DataStore) http.HandlerFunc {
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
			http.Error(w, "Failed to get wifi SSID stats", http.StatusInternalServerError)
			return
		}
		groupIDs, err := store.Group.ListDescendantGroupIDs(groupID)
		if err != nil {
			slog.Error("failed to resolve group subtree", "group_id", groupID, "error", err)
			http.Error(w, "Failed to get wifi SSID stats", http.StatusInternalServerError)
			return
		}
		devices, err := store.Device.ListDevicesByGroups(groupIDs)
		if err != nil {
			slog.Error("failed to list devices", "group_id", groupID, "error", err)
			http.Error(w, "Failed to get wifi SSID stats", http.StatusInternalServerError)
			return
		}
		deviceIDs := make([]int, len(devices))
		for i, d := range devices {
			deviceIDs[i] = d.ID
		}

		points, err := buildWifiSSIDPoints(store, deviceIDs, rng)
		if err != nil {
			slog.Error("failed to build wifi SSID stats", "group_id", groupID, "error", err)
			http.Error(w, "Failed to get wifi SSID stats", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(wifiSSIDResponse{Granularity: rng.granularity, GroupID: groupID, Points: points})
	}
}
