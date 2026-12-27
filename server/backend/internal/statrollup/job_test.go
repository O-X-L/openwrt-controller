package statrollup

import (
	"testing"
	"time"

	"controller/internal/db"
	"controller/internal/monitor"
	"controller/internal/types"
)

// TestRollupTierCascadeIsTransitivelyCorrect proves the design's core property: cascading
// raw→5m→1h equals one direct accumulation pass; if it drifts, coarser tiers report wrong numbers.
func TestRollupTierCascadeIsTransitivelyCorrect(t *testing.T) {
	hourStart := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	rawValues := []string{
		`{"load1":0.1}`, `{"load1":0.2}`, `{"load1":0.3}`, `{"load1":0.4}`,
	}
	direct, err := monitor.AccumulateRawValues(rawValues)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var storedRaw []types.Stat
	var storedRollups []types.StatRollup

	store := &db.DataStore{
		Stat: &db.TestMockStatStore{
			GetStatsInRangeFunc: func(monitorType string, from, to time.Time) ([]types.Stat, error) {
				var out []types.Stat
				for _, s := range storedRaw {
					if !s.RecordedAt.Before(from) && s.RecordedAt.Before(to) {
						out = append(out, s)
					}
				}
				return out, nil
			},
			GetEarliestStatTimeFunc: func(monitorType string) (*time.Time, error) {
				var earliest *time.Time
				for _, s := range storedRaw {
					if earliest == nil || s.RecordedAt.Before(*earliest) {
						r := s.RecordedAt
						earliest = &r
					}
				}
				return earliest, nil
			},
		},
		StatRollup: &db.TestMockStatRollupStore{
			GetLatestRollupBucketStartFunc: func(monitorType, granularity string) (*time.Time, error) {
				var latest *time.Time
				for _, r := range storedRollups {
					if r.MonitorType != monitorType || r.Granularity != granularity {
						continue
					}
					if latest == nil || r.BucketStart.After(*latest) {
						b := r.BucketStart
						latest = &b
					}
				}
				return latest, nil
			},
			GetEarliestRollupBucketStartFunc: func(monitorType, granularity string) (*time.Time, error) {
				var earliest *time.Time
				for _, r := range storedRollups {
					if r.MonitorType != monitorType || r.Granularity != granularity {
						continue
					}
					if earliest == nil || r.BucketStart.Before(*earliest) {
						b := r.BucketStart
						earliest = &b
					}
				}
				return earliest, nil
			},
			GetRollupsInRangeFunc: func(monitorType, granularity string, from, to time.Time) ([]types.StatRollup, error) {
				var out []types.StatRollup
				for _, r := range storedRollups {
					if r.MonitorType == monitorType && r.Granularity == granularity &&
						!r.BucketStart.Before(from) && r.BucketStart.Before(to) {
						out = append(out, r)
					}
				}
				return out, nil
			},
			AddRollupsFunc: func(rows []types.StatRollup) error {
				storedRollups = append(storedRollups, rows...)
				return nil
			},
		},
	}

	// Spread the 4 raw values across two 5-minute buckets within the hour, one device.
	for i, v := range rawValues {
		storedRaw = append(storedRaw, types.Stat{
			DeviceID: 1, MonitorType: "cpu-load", ValueJSON: v,
			RecordedAt: hourStart.Add(time.Duration(i) * 6 * time.Minute), // spans ~18 minutes
		})
	}

	fiveMin := Tiers[0]
	if err := rollupTier(store, "cpu-load", fiveMin); err != nil {
		t.Fatalf("unexpected error rolling up 5m: %v", err)
	}
	if len(storedRollups) == 0 {
		t.Fatalf("expected 5m rollup rows to be created")
	}

	oneHour := Tiers[1]
	if err := rollupTier(store, "cpu-load", oneHour); err != nil {
		t.Fatalf("unexpected error rolling up 1h: %v", err)
	}

	var hourRow *types.StatRollup
	for i := range storedRollups {
		if storedRollups[i].Granularity == "1h" {
			hourRow = &storedRollups[i]
		}
	}
	if hourRow == nil {
		t.Fatalf("expected an hourly rollup row to be created, got %+v", storedRollups)
	}

	got, err := monitor.ParseFieldAccs(hourRow.ValueJSON)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got["load1"] != direct["load1"] {
		t.Errorf("expected the cascaded 1h rollup to match direct accumulation, got %+v, want %+v", got["load1"], direct["load1"])
	}
}

func TestRollupTierNoSourceDataIsNoop(t *testing.T) {
	store := &db.DataStore{
		Stat: &db.TestMockStatStore{
			GetEarliestStatTimeFunc: func(monitorType string) (*time.Time, error) { return nil, nil },
		},
		StatRollup: &db.TestMockStatRollupStore{
			GetLatestRollupBucketStartFunc: func(monitorType, granularity string) (*time.Time, error) { return nil, nil },
			AddRollupsFunc: func(rows []types.StatRollup) error {
				t.Fatalf("expected no rollups to be written when there's no source data")
				return nil
			},
		},
	}

	if err := rollupTier(store, "cpu-load", Tiers[0]); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRollupTierRespectsMaxBucketsPerRun(t *testing.T) {
	// A far-past watermark forces a huge backfill; confirm the job caps buckets per run.
	var addCalls int
	tier := Tiers[0] // 5m

	oldWatermark := time.Now().Add(-100 * 24 * time.Hour).Truncate(tier.Duration)
	store := &db.DataStore{
		Stat: &db.TestMockStatStore{
			GetStatsInRangeFunc: func(monitorType string, from, to time.Time) ([]types.Stat, error) {
				return []types.Stat{{DeviceID: 1, MonitorType: monitorType, ValueJSON: `{"load1":0.1}`, RecordedAt: from}}, nil
			},
		},
		StatRollup: &db.TestMockStatRollupStore{
			GetLatestRollupBucketStartFunc: func(monitorType, granularity string) (*time.Time, error) {
				w := oldWatermark
				return &w, nil
			},
			AddRollupsFunc: func(rows []types.StatRollup) error {
				addCalls++
				return nil
			},
		},
	}

	if err := rollupTier(store, "cpu-load", tier); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if addCalls != maxBucketsPerRun {
		t.Errorf("expected exactly %d buckets processed (the per-run cap), got %d", maxBucketsPerRun, addCalls)
	}
}

// Identity tasks (hardware-model, mac-address, cpu-cores) never write stats; querying them every run
// is wasted work.
func TestRollupJobOnlyTouchesTheTypesThatRecordStats(t *testing.T) {
	asked := map[string]bool{}
	store := &db.DataStore{
		StatRollup: &db.TestMockStatRollupStore{
			GetLatestRollupBucketStartFunc: func(monitorType, granularity string) (*time.Time, error) {
				asked[monitorType] = true
				return nil, nil
			},
		},
		Stat: &db.TestMockStatStore{
			GetEarliestStatTimeFunc: func(string) (*time.Time, error) { return nil, nil },
		},
	}
	if err := NewRollupJob(store).Run(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	for _, task := range monitor.Tasks {
		wantRolledUp := monitor.IsValidType(task.Type)
		if asked[task.Type] != wantRolledUp {
			t.Errorf("%s: rolled up = %v, expected %v", task.Type, asked[task.Type], wantRolledUp)
		}
	}
	for _, identity := range []string{monitor.TypeHardwareModel, monitor.TypeMACAddress, monitor.TypeCPUCores} {
		if asked[identity] {
			t.Errorf("%s never records a stat and must not be rolled up", identity)
		}
	}
	if !asked[monitor.TypeCPULoad] || !asked[monitor.TypeRAMUsage] {
		t.Errorf("the metric types must still be rolled up, got %v", asked)
	}
}
