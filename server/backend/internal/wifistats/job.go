// Package wifistats computes the per-SSID×band Wi-Fi stats: a 3-tier (5m/1h/1d) rollup of
// types.WifiClient rows into types.WifiSSIDStat, mirroring internal/statrollup. Raw rows (one per
// client per sample) are the source of truth; each bucket stores "count" (clients/sample) and
// "signal" (dBm/client) as a monitor.FieldAcc map.
package wifistats

import (
	"log/slog"
	"time"

	"controller/internal/cleanup"
	"controller/internal/db"
	"controller/internal/monitor"
	"controller/internal/statrollup"
	"controller/internal/types"
)

// jobInterval matches the finest tier; most runs skip instantly.
const jobInterval = 5 * time.Minute

// maxBucketsPerRun bounds per-run backfill, same guard as statrollup.maxBucketsPerRun.
const maxBucketsPerRun = 500

// NewRollupJob computes the per-SSID×band 3-tier rollup via the same cleanup.Job/Runner as
// statrollup. 5m reads raw WifiClient rows, 1h reads 5m, 1d reads 1h.
func NewRollupJob(store *db.DataStore) cleanup.Job {
	return cleanup.Job{
		Name:     "wifi-ssid-rollup",
		Interval: jobInterval,
		Run: func() error {
			for _, tier := range statrollup.Tiers {
				if err := rollupTier(store, tier); err != nil {
					return err
				}
			}
			return nil
		},
	}
}

// NewStatsRetentionJob purges per-SSID rollups older than retention
// (config.GetWifiStatsRetentionHours, which falls back to default-stats retention).
func NewStatsRetentionJob(store *db.DataStore, retention time.Duration) cleanup.Job {
	return cleanup.Job{
		Name:     "wifi-ssid-stats-retention",
		Interval: time.Hour,
		Run: func() error {
			cutoff := time.Now().Add(-retention)
			deleted, err := store.WifiSSIDStat.DeleteWifiSSIDStatsOlderThan(cutoff)
			if err != nil {
				return err
			}
			if deleted > 0 {
				slog.Info("wifistats: purged old per-SSID stats", "deleted", deleted, "cutoff", cutoff)
			}
			return nil
		},
	}
}

// NewClientsRetentionJob purges raw per-client rows older than retention - the short-lived detail source.
func NewClientsRetentionJob(store *db.DataStore, retention time.Duration) cleanup.Job {
	return cleanup.Job{
		Name:     "wifi-clients-retention",
		Interval: time.Hour,
		Run: func() error {
			cutoff := time.Now().Add(-retention)
			deleted, err := store.WifiClient.DeleteWifiClientsOlderThan(cutoff)
			if err != nil {
				return err
			}
			if deleted > 0 {
				slog.Info("wifistats: purged old wifi clients", "deleted", deleted, "cutoff", cutoff)
			}
			return nil
		},
	}
}

// key is one (device, ssid, band) grouping.
type key struct {
	deviceID int
	ssid     string
	band     string
}

// rollupTier rolls up tier's fully-closed buckets since the last run, up to maxBucketsPerRun.
func rollupTier(store *db.DataStore, tier statrollup.Tier) error {
	start, err := nextBucketStart(store, tier)
	if err != nil {
		return err
	}
	if start == nil {
		return nil // no source data at all yet
	}

	lastClosed := time.Now().UTC().Truncate(tier.Duration)

	buckets := 0
	total := 0
	for b := *start; b.Before(lastClosed) && buckets < maxBucketsPerRun; b = b.Add(tier.Duration) {
		rows, err := computeBucketRollups(store, tier, b, b.Add(tier.Duration))
		if err != nil {
			return err
		}
		if len(rows) > 0 {
			if err := store.WifiSSIDStat.AddWifiSSIDStats(rows); err != nil {
				return err
			}
			total += len(rows)
		}
		buckets++
	}
	if total > 0 {
		slog.Info("wifistats: rolled up buckets", "granularity", tier.Granularity, "buckets", buckets, "rows", total)
	}
	return nil
}

// nextBucketStart mirrors statrollup.nextBucketStart, keyed by the wifi tables.
func nextBucketStart(store *db.DataStore, tier statrollup.Tier) (*time.Time, error) {
	watermark, err := store.WifiSSIDStat.GetLatestWifiSSIDStatBucketStart(tier.Granularity)
	if err != nil {
		return nil, err
	}
	if watermark != nil {
		next := watermark.Add(tier.Duration)
		return &next, nil
	}

	var earliest *time.Time
	if tier.Source == "" {
		earliest, err = store.WifiClient.GetEarliestWifiClientTime()
	} else {
		earliest, err = store.WifiSSIDStat.GetEarliestWifiSSIDStatBucketStart(tier.Source)
	}
	if err != nil {
		return nil, err
	}
	if earliest == nil {
		return nil, nil
	}
	truncated := earliest.UTC().Truncate(tier.Duration)
	return &truncated, nil
}

// computeBucketRollups returns one WifiSSIDStat row per (device, ssid, band) with data in
// [bucketStart, bucketEnd). The finest tier reads raw rows; coarser tiers combine the next finer.
func computeBucketRollups(store *db.DataStore, tier statrollup.Tier, bucketStart, bucketEnd time.Time) ([]types.WifiSSIDStat, error) {
	if tier.Source == "" {
		return computeRawBucket(store, bucketStart, bucketEnd)
	}

	rows, err := store.WifiSSIDStat.GetWifiSSIDStatsInRange(tier.Source, bucketStart, bucketEnd)
	if err != nil {
		return nil, err
	}
	byKey := map[key][]map[string]monitor.FieldAcc{}
	for _, r := range rows {
		acc, err := monitor.ParseFieldAccs(r.ValueJSON)
		if err != nil {
			return nil, err
		}
		k := key{deviceID: r.DeviceID, ssid: r.SSID, band: r.Band}
		byKey[k] = append(byKey[k], acc)
	}

	out := make([]types.WifiSSIDStat, 0, len(byKey))
	for k, accs := range byKey {
		valueJSON, err := monitor.MarshalFieldAccs(monitor.CombineFieldAccs(accs))
		if err != nil {
			return nil, err
		}
		out = append(out, types.WifiSSIDStat{
			DeviceID: k.deviceID, SSID: k.ssid, Band: k.band,
			Granularity: tier.Granularity, BucketStart: bucketStart, ValueJSON: valueJSON,
		})
	}
	return out, nil
}

// computeRawBucket accumulates raw rows into per-(device, ssid, band) buckets plus a per-device
// "total" (reserved empty SSID/band), keeping the per-sample alignment the per-SSID breakdown
// can't reconstruct. "count" gets one value per sample, "signal" one per client (dBm).
func computeRawBucket(store *db.DataStore, bucketStart, bucketEnd time.Time) ([]types.WifiSSIDStat, error) {
	clients, err := store.WifiClient.GetWifiClientsInRange(bucketStart, bucketEnd)
	if err != nil {
		return nil, err
	}

	type acc struct {
		count   monitor.FieldAcc
		signal  monitor.FieldAcc
		samples map[time.Time]int
	}
	m := map[key]*acc{}     // per (device, ssid, band)
	totals := map[int]*acc{} // per device (the reserved "" key)

	for _, c := range clients {
		k := key{deviceID: c.DeviceID, ssid: c.SSID, band: c.Band}
		if c.MAC == "" {
			// A presence row (zero clients on this SSID) still marks the
			// sample as 0 in both the per-SSID and the total buckets, so a
			// quiet SSID's average is over the same samples as the total.
			a := m[k]
			if a == nil {
				a = &acc{samples: map[time.Time]int{}}
				m[k] = a
			}
			if _, ok := a.samples[c.RecordedAt]; !ok {
				a.samples[c.RecordedAt] = 0
			}
			t := totals[c.DeviceID]
			if t == nil {
				t = &acc{samples: map[time.Time]int{}}
				totals[c.DeviceID] = t
			}
			if _, ok := t.samples[c.RecordedAt]; !ok {
				t.samples[c.RecordedAt] = 0
			}
			continue
		}
		a := m[k]
		if a == nil {
			a = &acc{samples: map[time.Time]int{}}
			m[k] = a
		}
		a.samples[c.RecordedAt]++
		addField(&a.signal, float64(c.Signal))

		t := totals[c.DeviceID]
		if t == nil {
			t = &acc{samples: map[time.Time]int{}}
			totals[c.DeviceID] = t
		}
		t.samples[c.RecordedAt]++
		addField(&t.signal, float64(c.Signal))
	}

	out := make([]types.WifiSSIDStat, 0, len(m)+len(totals))
	for k, a := range m {
		for _, n := range a.samples {
			addField(&a.count, float64(n))
		}
		valueJSON, err := marshalAcc(map[string]monitor.FieldAcc{"count": a.count, "signal": a.signal})
		if err != nil {
			return nil, err
		}
		out = append(out, types.WifiSSIDStat{
			DeviceID: k.deviceID, SSID: k.ssid, Band: k.band,
			Granularity: "5m", BucketStart: bucketStart, ValueJSON: valueJSON,
		})
	}
	for deviceID, t := range totals {
		for _, n := range t.samples {
			addField(&t.count, float64(n))
		}
		valueJSON, err := marshalAcc(map[string]monitor.FieldAcc{"count": t.count, "signal": t.signal})
		if err != nil {
			return nil, err
		}
		out = append(out, types.WifiSSIDStat{
			DeviceID: deviceID, SSID: "", Band: "",
			Granularity: "5m", BucketStart: bucketStart, ValueJSON: valueJSON,
		})
	}
	return out, nil
}

// marshalAcc serializes the two fields identically for per-SSID and total buckets.
func marshalAcc(fields map[string]monitor.FieldAcc) (string, error) {
	return monitor.MarshalFieldAccs(fields)
}

// addField accumulates v into a's sum/count/min/max.
func addField(a *monitor.FieldAcc, v float64) {
	if a.Count == 0 {
		a.Min = v
		a.Max = v
	}
	a.Sum += v
	a.Count++
	if v < a.Min {
		a.Min = v
	}
	if v > a.Max {
		a.Max = v
	}
}
