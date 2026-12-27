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

// AddRollups bulk-inserts every row in one call - the rollup job computes a
// whole tier's worth of buckets before writing. Normalizes each BucketStart
// to UTC before storing - see AddStat's doc comment (store_stat.go) for why.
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
// bucket_start already written for this (monitor_type, granularity) across
// every device - nil if none yet. One watermark per type+tier, not
// per-device: a device with no data in a bucket never gets a row for it.
func (s *DefaultStatRollupStore) GetLatestRollupBucketStart(monitorType, granularity string) (*time.Time, error) {
	// Fetches the actual latest row rather than a raw MAX(bucket_start)
	// aggregate - see GetEarliestStatTime's comment for why.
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
// (monitor_type, granularity) across every device (nil if none yet) - the
// rollup job's first-run start point for a coarser tier whose source is
// another rollup tier.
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
// (monitorType, granularity) in [from, to) - unscoped, since the rollup job
// computing the next-coarser tier processes the whole fleet at once.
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

// GetRollupsForDevicesInRangeForTypes is GetRollupsForDevicesInRange for
// several monitor types in one query (monitor_type IN ...).
func (s *DefaultStatRollupStore) GetRollupsForDevicesInRangeForTypes(deviceIDs []int, monitorTypes []string, granularity string, from, to time.Time) ([]types.StatRollup, error) {
	if len(deviceIDs) == 0 || len(monitorTypes) == 0 {
		return []types.StatRollup{}, nil
	}
	rows := []types.StatRollup{}
	if err := s.DB.Where("device_id IN ? AND monitor_type IN ? AND granularity = ? AND bucket_start >= ? AND bucket_start < ?",
		deviceIDs, monitorTypes, granularity, from.UTC(), to.UTC()).
		Order("bucket_start ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// DeleteRollupsOlderThan purges one tier's rows older than cutoff - each
// tier has its own retention job/cutoff, since a coarser tier's rows are
// far more compact and worth keeping longer.
func (s *DefaultStatRollupStore) DeleteRollupsOlderThan(granularity string, cutoff time.Time) (int64, error) {
	res := s.DB.Where("granularity = ? AND bucket_start < ?", granularity, cutoff.UTC()).Delete(&types.StatRollup{})
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}
