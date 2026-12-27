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

// jobInterval matches the finest tier; most runs skip quickly, so frequent checks cost little.
const jobInterval = 5 * time.Minute

// maxBucketsPerRun bounds one run's backfill so a huge first-run backfill can't stall cleanup.Runner.Stop(); the rest is picked up next run.
const maxBucketsPerRun = 500

// NewRollupJob computes Roadmap.md's B9 cascading rollup via the cleanup.Job/Runner primitive.
// Each run rolls up, for every monitor.StatTypes type and every Tier in order, buckets closed
// since the last run. Identity tasks aren't in StatTypes: they never record stats.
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

// rollupTier rolls up tier's fully-closed buckets for monitorType since the last run, up to maxBucketsPerRun.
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

// nextBucketStart returns the next bucket boundary tier still needs: right after the last rolled-up
// one, or (on first run) the bucket holding the earliest source data (raw stats for the finest tier,
// the next-finer rollup otherwise). nil means no source data yet.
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

// computeBucketRollups accumulates tier's source rows in [bucketStart, bucketEnd) into one
// StatRollup row per device with data in that window.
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

// NewRetentionJob purges one tier's rows older than retention - each tier gets its own cutoff
// (config.GetStatsRollup{5M,1H,1D}RetentionHours), since coarser rows are compact and kept longer.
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

// RetentionFor returns the configured retention for a granularity, so cmd/controller can wire
// NewRetentionJob without its own switch.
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
