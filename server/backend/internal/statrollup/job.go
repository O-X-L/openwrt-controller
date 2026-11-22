package statrollup

import (
	"log/slog"
	"time"

	"controller/internal/cleanup"
	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/monitor"
	"controller/internal/types"
)

// jobInterval matches the finest tier - most runs find no newly-closed
// hourly/daily bucket and skip that tier's work almost instantly, so
// checking this often costs little.
const jobInterval = 5 * time.Minute

// maxBucketsPerRun bounds how much backfill one job invocation will do -
// without this, a large first-run backfill (weeks of raw history rolling
// up for the first time) could make one Run() call - and therefore
// cleanup.Runner.Stop()'s wait - take a very long time. Whatever's left
// over just gets picked up on the next run.
const maxBucketsPerRun = 500

// NewRollupJob computes Roadmap.md's B9 cascading rollup - registered via
// the existing cleanup.Job/Runner scheduling primitive, no new scheduling
// mechanism. Every run, for every stats-recorded monitor type
// (monitor.StatTypes - the identity tasks were never stats-table metrics in
// the first place, the heartbeat's agent-memory is one) and
// every Tier in order, rolls up whatever buckets have fully closed since the
// last run.
func NewRollupJob(store *db.DataStore) cleanup.Job {
	return cleanup.Job{
		Name:     "stat-rollup",
		Interval: jobInterval,
		Run: func() error {
			for _, monitorType := range monitor.StatTypes() {
				for _, tier := range Tiers {
					if err := rollupTier(store, monitorType, tier); err != nil {
						return err
					}
				}
			}
			return nil
		},
	}
}

// rollupTier rolls up every fully-closed bucket of tier for monitorType
// since the last run, up to maxBucketsPerRun.
func rollupTier(store *db.DataStore, monitorType string, tier Tier) error {
	start, err := nextBucketStart(store, monitorType, tier)
	if err != nil {
		return err
	}
	if start == nil {
		return nil // no source data at all yet - nothing to roll up
	}

	lastClosed := time.Now().UTC().Truncate(tier.Duration)

	buckets := 0
	total := 0
	for bucketStart := *start; bucketStart.Before(lastClosed) && buckets < maxBucketsPerRun; bucketStart = bucketStart.Add(tier.Duration) {
		bucketEnd := bucketStart.Add(tier.Duration)
		rows, err := computeBucketRollups(store, monitorType, tier, bucketStart, bucketEnd)
		if err != nil {
			return err
		}
		if len(rows) > 0 {
			if err := store.StatRollup.AddRollups(rows); err != nil {
				return err
			}
			total += len(rows)
		}
		buckets++
	}
	if total > 0 {
		slog.Info("statrollup: rolled up buckets", "monitor_type", monitorType, "granularity", tier.Granularity, "buckets", buckets, "rows", total)
	}
	return nil
}

// nextBucketStart returns the first bucket boundary this tier still needs
// to process: the bucket right after the last one already rolled up, or -
// on a tier+monitor_type's very first run - the bucket containing the
// earliest available source data (raw stats for the finest tier, the
// next-finer rollup tier otherwise). nil means there's no source data at
// all yet.
func nextBucketStart(store *db.DataStore, monitorType string, tier Tier) (*time.Time, error) {
	watermark, err := store.StatRollup.GetLatestRollupBucketStart(monitorType, tier.Granularity)
	if err != nil {
		return nil, err
	}
	if watermark != nil {
		next := watermark.Add(tier.Duration)
		return &next, nil
	}

	var earliest *time.Time
	if tier.Source == "" {
		earliest, err = store.Stat.GetEarliestStatTime(monitorType)
	} else {
		earliest, err = store.StatRollup.GetEarliestRollupBucketStart(monitorType, tier.Source)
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

// computeBucketRollups reads tier's source rows for monitorType within
// [bucketStart, bucketEnd), accumulates them per device, and returns one
// new StatRollup row per device that had any source data in that window.
func computeBucketRollups(store *db.DataStore, monitorType string, tier Tier, bucketStart, bucketEnd time.Time) ([]types.StatRollup, error) {
	perDevice := map[int]map[string]monitor.FieldAcc{}

	if tier.Source == "" {
		stats, err := store.Stat.GetStatsInRange(monitorType, bucketStart, bucketEnd)
		if err != nil {
			return nil, err
		}
		byDevice := map[int][]string{}
		for _, s := range stats {
			byDevice[s.DeviceID] = append(byDevice[s.DeviceID], s.ValueJSON)
		}
		for deviceID, values := range byDevice {
			acc, err := monitor.AccumulateRawValues(values)
			if err != nil {
				return nil, err
			}
			perDevice[deviceID] = acc
		}
	} else {
		rows, err := store.StatRollup.GetRollupsInRange(monitorType, tier.Source, bucketStart, bucketEnd)
		if err != nil {
			return nil, err
		}
		byDevice := map[int][]map[string]monitor.FieldAcc{}
		for _, r := range rows {
			acc, err := monitor.ParseFieldAccs(r.ValueJSON)
			if err != nil {
				return nil, err
			}
			byDevice[r.DeviceID] = append(byDevice[r.DeviceID], acc)
		}
		for deviceID, accs := range byDevice {
			perDevice[deviceID] = monitor.CombineFieldAccs(accs)
		}
	}

	rows := make([]types.StatRollup, 0, len(perDevice))
	for deviceID, acc := range perDevice {
		valueJSON, err := monitor.MarshalFieldAccs(acc)
		if err != nil {
			return nil, err
		}
		rows = append(rows, types.StatRollup{
			DeviceID:    deviceID,
			MonitorType: monitorType,
			Granularity: tier.Granularity,
			BucketStart: bucketStart,
			ValueJSON:   valueJSON,
		})
	}
	return rows, nil
}

// NewRetentionJob purges one tier's rows older than retention - each tier
// gets its own job/cutoff (see internal/config.GetStatsRollup{5M,1H,1D}RetentionHours),
// since a coarser tier's rows are far more compact and worth keeping much
// longer than a finer one's.
func NewRetentionJob(store *db.DataStore, granularity string, retention time.Duration) cleanup.Job {
	return cleanup.Job{
		Name:     "stat-rollup-retention-" + granularity,
		Interval: time.Hour,
		Run: func() error {
			cutoff := time.Now().Add(-retention)
			deleted, err := store.StatRollup.DeleteRollupsOlderThan(granularity, cutoff)
			if err != nil {
				return err
			}
			if deleted > 0 {
				slog.Info("statrollup: purged old rollups", "granularity", granularity, "deleted", deleted, "cutoff", cutoff)
			}
			return nil
		},
	}
}

// RetentionFor returns the configured retention duration for one of Tiers'
// granularities - a small lookup so cmd/controller/main.go doesn't need
// its own switch over granularity strings when wiring NewRetentionJob for
// each tier.
func RetentionFor(granularity string) time.Duration {
	switch granularity {
	case "5m":
		return time.Duration(config.GetStatsRollup5MRetentionHours()) * time.Hour
	case "1h":
		return time.Duration(config.GetStatsRollup1HRetentionHours()) * time.Hour
	case "1d":
		return time.Duration(config.GetStatsRollup1DRetentionHours()) * time.Hour
	default:
		return 0
	}
}
