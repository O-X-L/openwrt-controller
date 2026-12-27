package db

import (
	"errors"
	"time"

	"gorm.io/gorm"

	"controller/internal/types"
)

type DefaultStatStore struct {
	DB *gorm.DB
}

// AddStat normalizes recordedAt to UTC before storing, regardless of the
// zone the caller passed - required for SQLite: unlike Postgres's timestamptz
// (which normalizes any input zone), SQLite's TEXT storage compares two
// time.Time values for the same instant as *unequal* if they carry different
// Locations. Every write and range-query parameter in this file gets the same
// treatment, so nothing downstream (internal/statrollup's UTC bucket
// boundaries in particular) can silently stop matching depending on the
// writer's timezone.
func (s *DefaultStatStore) AddStat(deviceID int, monitorType, valueJSON string, recordedAt time.Time) error {
	stat := types.Stat{DeviceID: deviceID, MonitorType: monitorType, ValueJSON: valueJSON, RecordedAt: recordedAt.UTC()}
	return s.DB.Create(&stat).Error
}

func (s *DefaultStatStore) GetLastStats(deviceID int, monitorType string, limit int) ([]types.Stat, error) {
	stats := []types.Stat{}
	if err := s.DB.Where("device_id = ? AND monitor_type = ?", deviceID, monitorType).
		Order("id DESC").Limit(limit).Find(&stats).Error; err != nil {
		return nil, err
	}
	return stats, nil
}

// GetLastStatsForDevices returns each device's most recent stat row for
// monitorType (a device with none is absent, not an error) - the batch
// counterpart to GetLastStats, aggregating in one query instead of N.
func (s *DefaultStatStore) GetLastStatsForDevices(deviceIDs []int, monitorType string) ([]types.Stat, error) {
	if len(deviceIDs) == 0 {
		return []types.Stat{}, nil
	}

	var maxIDs []int
	if err := s.DB.Model(&types.Stat{}).
		Where("device_id IN ? AND monitor_type = ?", deviceIDs, monitorType).
		Group("device_id").
		Pluck("MAX(id)", &maxIDs).Error; err != nil {
		return nil, err
	}
	if len(maxIDs) == 0 {
		return []types.Stat{}, nil
	}

	stats := []types.Stat{}
	if err := s.DB.Where("id IN ?", maxIDs).Order("device_id ASC").Find(&stats).Error; err != nil {
		return nil, err
	}
	return stats, nil
}

// GetLastStatsForDevicesForTypes is GetLastStatsForDevices for several monitor
// types in one query (MAX(id) GROUP BY device_id, monitor_type).
func (s *DefaultStatStore) GetLastStatsForDevicesForTypes(deviceIDs []int, monitorTypes []string) ([]types.Stat, error) {
	if len(deviceIDs) == 0 || len(monitorTypes) == 0 {
		return []types.Stat{}, nil
	}

	var maxIDs []int
	if err := s.DB.Model(&types.Stat{}).
		Where("device_id IN ? AND monitor_type IN ?", deviceIDs, monitorTypes).
		Group("device_id, monitor_type").
		Pluck("MAX(id)", &maxIDs).Error; err != nil {
		return nil, err
	}
	if len(maxIDs) == 0 {
		return []types.Stat{}, nil
	}

	stats := []types.Stat{}
	if err := s.DB.Where("id IN ?", maxIDs).Order("device_id ASC").Find(&stats).Error; err != nil {
		return nil, err
	}
	return stats, nil
}

// GetStatsInRange returns every device's raw rows for monitorType in
// [from, to) - unscoped, since the rollup job (the only caller) processes
// the whole fleet at once.
func (s *DefaultStatStore) GetStatsInRange(monitorType string, from, to time.Time) ([]types.Stat, error) {
	stats := []types.Stat{}
	if err := s.DB.Where("monitor_type = ? AND recorded_at >= ? AND recorded_at < ?", monitorType, from.UTC(), to.UTC()).
		Order("device_id ASC").Find(&stats).Error; err != nil {
		return nil, err
	}
	return stats, nil
}

// GetStatsInRangeForDevices is GetStatsInRange scoped to a device set -
// used only by the timeseries endpoint's tail-fill
// (internal/statrollup.ResolveWindow).
func (s *DefaultStatStore) GetStatsInRangeForDevices(deviceIDs []int, monitorType string, from, to time.Time) ([]types.Stat, error) {
	if len(deviceIDs) == 0 {
		return []types.Stat{}, nil
	}
	stats := []types.Stat{}
	if err := s.DB.Where("device_id IN ? AND monitor_type = ? AND recorded_at >= ? AND recorded_at < ?", deviceIDs, monitorType, from.UTC(), to.UTC()).
		Order("device_id ASC").Find(&stats).Error; err != nil {
		return nil, err
	}
	return stats, nil
}

// GetStatsInRangeForDevicesForTypes is GetStatsInRangeForDevices for several
// monitor types in one query (monitor_type IN ...).
func (s *DefaultStatStore) GetStatsInRangeForDevicesForTypes(deviceIDs []int, monitorTypes []string, from, to time.Time) ([]types.Stat, error) {
	if len(deviceIDs) == 0 || len(monitorTypes) == 0 {
		return []types.Stat{}, nil
	}
	stats := []types.Stat{}
	if err := s.DB.Where("device_id IN ? AND monitor_type IN ? AND recorded_at >= ? AND recorded_at < ?", deviceIDs, monitorTypes, from.UTC(), to.UTC()).
		Order("device_id ASC").Find(&stats).Error; err != nil {
		return nil, err
	}
	return stats, nil
}

// GetEarliestStatTime returns the oldest recorded_at for monitorType across
// every device (nil if none yet) - the rollup job's starting point on its
// first run, so pre-existing raw history gets rolled up.
func (s *DefaultStatStore) GetEarliestStatTime(monitorType string) (*time.Time, error) {
	// Fetches the actual earliest row rather than a raw MIN(recorded_at)
	// aggregate: GORM's struct-scan reliably converts a real column to
	// time.Time, but scanning a raw aggregate's result does not on every
	// dialect (SQLite returns it as a plain string).
	var stat types.Stat
	err := s.DB.Where("monitor_type = ?", monitorType).Order("recorded_at ASC").First(&stat).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &stat.RecordedAt, nil
}

// DeleteStatsOlderThanForGroup deletes only the given group's member
// devices' stats - retention is per group, not a single global cutoff.
func (s *DefaultStatStore) DeleteStatsOlderThanForGroup(groupID int, cutoff time.Time) (int64, error) {
	res := s.DB.Where("recorded_at < ? AND device_id IN (?)", cutoff.UTC(),
		s.DB.Model(&types.Device{}).Select("id").Where("group_id = ?", groupID),
	).Delete(&types.Stat{})
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}
