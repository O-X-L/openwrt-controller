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

// AddStat normalizes recordedAt to UTC before storing, regardless of what
// zone the caller passed it in - required for SQLite specifically: unlike
// Postgres's timestamptz (which normalizes any input zone to a canonical
// internal representation), SQLite's TEXT-based storage compares two
// time.Time values representing the exact same instant as *unequal* if
// they carry different Locations (confirmed directly - a value stored
// with a +02:00 offset is invisible to a later query using UTC-zoned
// range bounds, even though it's the same instant). Every write and every
// range-query parameter in this file gets the same treatment, so nothing
// downstream (internal/statrollup's UTC-based bucket boundaries in
// particular) can silently stop matching rows depending on the writer's
// local timezone.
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

// GetLastStatsForDevices returns each of deviceIDs' single most recent stat
// row for monitorType (a device with none is simply absent from the
// result, not an error) - the batch counterpart to GetLastStats, for
// aggregating across many devices in one query instead of N.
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

// GetStatsInRange returns every device's raw rows for monitorType recorded
// in [from, to) - not scoped to any device set, since the rollup job (the
// only caller) processes the whole fleet at once; group-scoping only
// happens at query time (see GetStatsInRangeForDevices).
func (s *DefaultStatStore) GetStatsInRange(monitorType string, from, to time.Time) ([]types.Stat, error) {
	stats := []types.Stat{}
	if err := s.DB.Where("monitor_type = ? AND recorded_at >= ? AND recorded_at < ?", monitorType, from.UTC(), to.UTC()).
		Order("device_id ASC").Find(&stats).Error; err != nil {
		return nil, err
	}
	return stats, nil
}

// GetStatsInRangeForDevices is GetStatsInRange scoped to a specific device
// set - used only by the timeseries endpoint's tail-fill
// (internal/statrollup.ResolveWindow) to read the sliver of raw data below
// the finest rollup tier's own closed-bucket boundary.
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

// GetEarliestStatTime returns the oldest recorded_at for monitorType across
// every device (nil if there's no raw data at all yet) - used only by the
// rollup job (internal/statrollup) to pick a starting point on its very
// first run, so a fleet that already has weeks of raw history gets that
// history rolled up instead of the graph starting from a blank slate.
func (s *DefaultStatStore) GetEarliestStatTime(monitorType string) (*time.Time, error) {
	// Fetches the actual earliest row (ordered + limited) rather than a raw
	// MIN(recorded_at) aggregate: GORM's normal struct-scan path reliably
	// converts a real column value to time.Time, but scanning a raw
	// aggregate expression's result directly does not on every dialect
	// (SQLite in particular returns it as a plain string, not a typed
	// value).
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
// devices' stats - retention is resolved per group (internal/cleanup's
// stats-retention job), not a single global cutoff.
func (s *DefaultStatStore) DeleteStatsOlderThanForGroup(groupID int, cutoff time.Time) (int64, error) {
	res := s.DB.Where("recorded_at < ? AND device_id IN (?)", cutoff.UTC(),
		s.DB.Model(&types.Device{}).Select("id").Where("group_id = ?", groupID),
	).Delete(&types.Stat{})
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}
