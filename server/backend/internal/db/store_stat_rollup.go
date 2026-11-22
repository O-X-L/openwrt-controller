package db

import (
	"errors"
	"time"

	"gorm.io/gorm"

	"controller/internal/types"
)

type DefaultStatRollupStore struct {
	DB *gorm.DB
}

// AddRollups bulk-inserts every row in one call - the rollup job always
// computes a whole tier's worth of new buckets before writing, never one
// row at a time. Normalizes each row's BucketStart to UTC before storing -
// see AddStat's doc comment (store_stat.go) for why: SQLite compares two
// time.Time values representing the same instant as unequal if they carry
// different Locations, unlike Postgres's timestamptz.
func (s *DefaultStatRollupStore) AddRollups(rows []types.StatRollup) error {
	if len(rows) == 0 {
		return nil
	}
	for i := range rows {
		rows[i].BucketStart = rows[i].BucketStart.UTC()
	}
	return s.DB.Create(&rows).Error
}

// GetLatestRollupBucketStart is the rollup job's watermark: the newest
// bucket_start already written for this (monitor_type, granularity),
// across every device - nil if none yet (first run, or a brand new
// monitor_type/tier combination). One watermark per type+tier, not
// per-device: a device with no data in a given bucket simply never gets a
// row for it, same "absent, not an error" convention GetLastStatsForDevices
// already established.
func (s *DefaultStatRollupStore) GetLatestRollupBucketStart(monitorType, granularity string) (*time.Time, error) {
	// Fetches the actual latest row (ordered + limited) rather than a raw
	// MAX(bucket_start) aggregate - see GetEarliestStatTime's comment for
	// why a raw aggregate scan into time.Time isn't portable across
	// dialects.
	var row types.StatRollup
	err := s.DB.Where("monitor_type = ? AND granularity = ?", monitorType, granularity).
		Order("bucket_start DESC").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row.BucketStart, nil
}

// GetEarliestRollupBucketStart returns the oldest bucket_start for this
// (monitor_type, granularity) across every device (nil if none yet) - used
// only by the rollup job to pick a starting point, on its very first run,
// for a coarser tier whose source is another rollup tier rather than raw
// stats.
func (s *DefaultStatRollupStore) GetEarliestRollupBucketStart(monitorType, granularity string) (*time.Time, error) {
	var row types.StatRollup
	err := s.DB.Where("monitor_type = ? AND granularity = ?", monitorType, granularity).
		Order("bucket_start ASC").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row.BucketStart, nil
}

// GetRollupsInRange returns every device's rollup rows for
// (monitorType, granularity) in [from, to) - not scoped to any device set,
// since the rollup job computing the next-coarser tier processes the whole
// fleet at once.
func (s *DefaultStatRollupStore) GetRollupsInRange(monitorType, granularity string, from, to time.Time) ([]types.StatRollup, error) {
	rows := []types.StatRollup{}
	if err := s.DB.Where("monitor_type = ? AND granularity = ? AND bucket_start >= ? AND bucket_start < ?",
		monitorType, granularity, from.UTC(), to.UTC()).
		Order("device_id ASC, bucket_start ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// GetRollupsForDevicesInRange is GetRollupsInRange scoped to a specific
// device set - the group-scoped read the timeseries endpoint uses.
func (s *DefaultStatRollupStore) GetRollupsForDevicesInRange(deviceIDs []int, monitorType, granularity string, from, to time.Time) ([]types.StatRollup, error) {
	if len(deviceIDs) == 0 {
		return []types.StatRollup{}, nil
	}
	rows := []types.StatRollup{}
	if err := s.DB.Where("device_id IN ? AND monitor_type = ? AND granularity = ? AND bucket_start >= ? AND bucket_start < ?",
		deviceIDs, monitorType, granularity, from.UTC(), to.UTC()).
		Order("bucket_start ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// DeleteRollupsOlderThan purges one tier's rows older than cutoff - each
// tier gets its own retention job/cutoff (internal/statrollup), since a
// coarser tier's rows are far more compact and worth keeping much longer.
func (s *DefaultStatRollupStore) DeleteRollupsOlderThan(granularity string, cutoff time.Time) (int64, error) {
	res := s.DB.Where("granularity = ? AND bucket_start < ?", granularity, cutoff.UTC()).Delete(&types.StatRollup{})
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}
