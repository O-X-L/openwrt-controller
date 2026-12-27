package statrollup

import (
	"time"

	"controller/internal/db"
	"controller/internal/monitor"
)

// ResolveWindow resolves [from, to) into one combined accumulator map, reading Tiers[tierIndex] and
// recursing to finer tiers (then raw data) for the part its rollups don't cover - a tier's current
// bucket is never rolled up. tierIndex -1 reads raw stats directly. This is the timeseries endpoint's
// tail-fill (see internal/apiserver/stat.HandleGetTimeseries): the bulk of a range comes from the
// requested tier, and this fills the gap to "now".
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

// ResolveWindowPerDevice is ResolveWindow without the cross-device combine: one accumulator per
// device. The timeseries endpoint uses it for a gauge's group total (monitor.SumAcrossDevices),
// which a combined map can't express.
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
	// closedBoundary is "now" truncated to this tier's bucket size: buckets before it are closed and
	// rollup-backed; the current bucket isn't and needs the recursive fallback.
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

// ResolveWindowPerDeviceForTypes is ResolveWindowPerDevice for several monitor types at once (one
// batched read per tier). The dashboard uses it to fill every chart's open bucket.
func ResolveWindowPerDeviceForTypes(store *db.DataStore, deviceIDs []int, monitorTypes []string, tierIndex int, from, to time.Time) (map[string]map[int]map[string]monitor.FieldAcc, error) {
	result := make(map[string]map[int]map[string]monitor.FieldAcc, len(monitorTypes))
	for _, t := range monitorTypes {
		result[t] = map[int]map[string]monitor.FieldAcc{}
	}
	if len(monitorTypes) == 0 || !from.Before(to) {
		return result, nil
	}

	if tierIndex < 0 {
		stats, err := store.Stat.GetStatsInRangeForDevicesForTypes(deviceIDs, monitorTypes, from, to)
		if err != nil {
			return nil, err
		}
		byTypeDevice := map[string]map[int][]string{}
		for _, s := range stats {
			if byTypeDevice[s.MonitorType] == nil {
				byTypeDevice[s.MonitorType] = map[int][]string{}
			}
			byTypeDevice[s.MonitorType][s.DeviceID] = append(byTypeDevice[s.MonitorType][s.DeviceID], s.ValueJSON)
		}
		for t, byDevice := range byTypeDevice {
			for id, values := range byDevice {
				acc, err := monitor.AccumulateRawValues(values)
				if err != nil {
					return nil, err
				}
				result[t][id] = acc
			}
		}
		return result, nil
	}

	tier := Tiers[tierIndex]
	closedBoundary := time.Now().UTC().Truncate(tier.Duration)

	perTypeDevice := map[string]map[int][]map[string]monitor.FieldAcc{}

	closedEnd := to
	if closedBoundary.Before(closedEnd) {
		closedEnd = closedBoundary
	}
	if from.Before(closedEnd) {
		rows, err := store.StatRollup.GetRollupsForDevicesInRangeForTypes(deviceIDs, monitorTypes, tier.Granularity, from, closedEnd)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			acc, err := monitor.ParseFieldAccs(r.ValueJSON)
			if err != nil {
				return nil, err
			}
			if perTypeDevice[r.MonitorType] == nil {
				perTypeDevice[r.MonitorType] = map[int][]map[string]monitor.FieldAcc{}
			}
			perTypeDevice[r.MonitorType][r.DeviceID] = append(perTypeDevice[r.MonitorType][r.DeviceID], acc)
		}
	}

	tailStart := from
	if closedBoundary.After(tailStart) {
		tailStart = closedBoundary
	}
	var tail map[string]map[int]map[string]monitor.FieldAcc
	if tailStart.Before(to) {
		var err error
		tail, err = ResolveWindowPerDeviceForTypes(store, deviceIDs, monitorTypes, tierIndex-1, tailStart, to)
		if err != nil {
			return nil, err
		}
	}

	for _, t := range monitorTypes {
		merged := map[int][]map[string]monitor.FieldAcc{}
		for id, accs := range perTypeDevice[t] {
			merged[id] = append(merged[id], accs...)
		}
		if tail != nil {
			for id, acc := range tail[t] {
				merged[id] = append(merged[id], acc)
			}
		}
		for id, accs := range merged {
			result[t][id] = monitor.CombineFieldAccs(accs)
		}
	}
	return result, nil
}
