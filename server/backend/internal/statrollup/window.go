package statrollup

import (
	"time"

	"controller/internal/db"
	"controller/internal/monitor"
)

// ResolveWindow resolves [from, to) for the given device set + monitor
// type into a single combined accumulator map, starting at
// Tiers[tierIndex] and recursing to finer tiers (then raw data) for
// whatever part of the window that tier's own rollups don't cover yet -
// the current, still-open bucket at any tier is never rolled up, since the
// rollup job only ever processes fully-closed buckets. tierIndex ranges
// from len(Tiers)-1 down to 0; a tierIndex of -1 is the recursion's base
// case (read raw stats directly).
//
// This is the timeseries endpoint's tail-fill (see
// internal/apiserver/stat.HandleGetTimeseries): the bulk of a requested
// range is read directly from the requested tier in one call, and
// ResolveWindow is only ever invoked for the small remaining gap between
// that tier's last closed bucket and "now".
func ResolveWindow(store *db.DataStore, deviceIDs []int, monitorType string, tierIndex int, from, to time.Time) (map[string]monitor.FieldAcc, error) {
	perDevice, err := ResolveWindowPerDevice(store, deviceIDs, monitorType, tierIndex, from, to)
	if err != nil {
		return nil, err
	}
	accs := make([]map[string]monitor.FieldAcc, 0, len(perDevice))
	for _, acc := range perDevice {
		accs = append(accs, acc)
	}
	return monitor.CombineFieldAccs(accs), nil
}

// ResolveWindowPerDevice is ResolveWindow without the final cross-device
// combine: it resolves [from, to) into one accumulator map per device that
// reported data in the window (device id -> accumulator). The timeseries
// endpoint uses it to derive the group total of a gauge
// (monitor.SumAcrossDevices), which a combined map alone cannot express.
func ResolveWindowPerDevice(store *db.DataStore, deviceIDs []int, monitorType string, tierIndex int, from, to time.Time) (map[int]map[string]monitor.FieldAcc, error) {
	if !from.Before(to) {
		return map[int]map[string]monitor.FieldAcc{}, nil
	}

	if tierIndex < 0 {
		stats, err := store.Stat.GetStatsInRangeForDevices(deviceIDs, monitorType, from, to)
		if err != nil {
			return nil, err
		}
		byDevice := map[int][]string{}
		for _, s := range stats {
			byDevice[s.DeviceID] = append(byDevice[s.DeviceID], s.ValueJSON)
		}
		out := map[int]map[string]monitor.FieldAcc{}
		for id, values := range byDevice {
			acc, err := monitor.AccumulateRawValues(values)
			if err != nil {
				return nil, err
			}
			out[id] = acc
		}
		return out, nil
	}

	tier := Tiers[tierIndex]
	// closedBoundary is real wall-clock "now" truncated to this tier's
	// bucket size - buckets before it have fully closed and are safe to
	// read from stat_rollups; the tier's current bucket (closedBoundary
	// onward) hasn't been rolled up yet and needs the recursive fallback.
	closedBoundary := time.Now().UTC().Truncate(tier.Duration)

	perDevice := map[int][]map[string]monitor.FieldAcc{}

	closedEnd := to
	if closedBoundary.Before(closedEnd) {
		closedEnd = closedBoundary
	}
	if from.Before(closedEnd) {
		rows, err := store.StatRollup.GetRollupsForDevicesInRange(deviceIDs, monitorType, tier.Granularity, from, closedEnd)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			acc, err := monitor.ParseFieldAccs(r.ValueJSON)
			if err != nil {
				return nil, err
			}
			perDevice[r.DeviceID] = append(perDevice[r.DeviceID], acc)
		}
	}

	tailStart := from
	if closedBoundary.After(tailStart) {
		tailStart = closedBoundary
	}
	if tailStart.Before(to) {
		tail, err := ResolveWindowPerDevice(store, deviceIDs, monitorType, tierIndex-1, tailStart, to)
		if err != nil {
			return nil, err
		}
		for id, acc := range tail {
			perDevice[id] = append(perDevice[id], acc)
		}
	}

	out := map[int]map[string]monitor.FieldAcc{}
	for id, accs := range perDevice {
		out[id] = monitor.CombineFieldAccs(accs)
	}
	return out, nil
}
