package db

import (
	"errors"
	"time"

	"gorm.io/gorm"

	"controller/internal/types"
)

type DefaultWifiClientStore struct {
	DB *gorm.DB
}

// AddWifiClients bulk-inserts one sample's per-client rows in one call -
// written together by mqttservice.recordWifiClients so all clients of one
// sample share one recorded_at (what internal/wifistats uses to count
// per-sample clients). Normalizes recordedAt to UTC for the same SQLite
// TEXT-comparison caveat as DefaultStatStore.AddStat.
func (s *DefaultWifiClientStore) AddWifiClients(rows []types.WifiClient) error {
	if len(rows) == 0 {
		return nil
	}
	for i := range rows {
		rows[i].RecordedAt = rows[i].RecordedAt.UTC()
	}
	return s.DB.Create(&rows).Error
}

// GetWifiClientsInRange returns every device's raw client rows recorded in
// [from, to), ordered so internal/wifistats can group per device+ssid+band in
// one pass.
func (s *DefaultWifiClientStore) GetWifiClientsInRange(from, to time.Time) ([]types.WifiClient, error) {
	rows := []types.WifiClient{}
	if err := s.DB.Where("recorded_at >= ? AND recorded_at < ?", from.UTC(), to.UTC()).
		Order("device_id ASC, ssid ASC, band ASC, recorded_at ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// GetWifiClientsInRangeForDevices is GetWifiClientsInRange scoped to a device
// set - the per-client detail view's read.
func (s *DefaultWifiClientStore) GetWifiClientsInRangeForDevices(deviceIDs []int, from, to time.Time) ([]types.WifiClient, error) {
	if len(deviceIDs) == 0 {
		return []types.WifiClient{}, nil
	}
	rows := []types.WifiClient{}
	if err := s.DB.Where("device_id IN ? AND recorded_at >= ? AND recorded_at < ?", deviceIDs, from.UTC(), to.UTC()).
		Order("recorded_at ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// GetEarliestWifiClientTime returns the oldest recorded_at across every
// device (nil if there's no raw data yet) - internal/wifistats's rollup start
// point on its first run.
func (s *DefaultWifiClientStore) GetEarliestWifiClientTime() (*time.Time, error) {
	var row types.WifiClient
	err := s.DB.Order("recorded_at ASC").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row.RecordedAt, nil
}

// wifiClientCountWindow is how recent a device's sample must be for its
// client count to be considered "current" - anything older means the device
// stopped reporting and its count is left unknown rather than shown stale.
const wifiClientCountWindow = 10 * time.Minute

// GetWifiClientCountsForDevices returns, per device, the number of clients in
// its most recent sample. A zero-client sample is 0 (its presence row
// distinguishes it from "never reported"); a device with no sample within
// wifiClientCountWindow is simply absent from the result.
func (s *DefaultWifiClientStore) GetWifiClientCountsForDevices(deviceIDs []int) (map[int]int, error) {
	if len(deviceIDs) == 0 {
		return map[int]int{}, nil
	}
	cutoff := time.Now().UTC().Add(-wifiClientCountWindow)
	rows := []types.WifiClient{}
	if err := s.DB.Where("device_id IN ? AND recorded_at >= ?", deviceIDs, cutoff).
		Order("recorded_at DESC").Find(&rows).Error; err != nil {
		return nil, err
	}

	latest := map[int]time.Time{}
	counts := map[int]int{}
	for _, r := range rows {
		if t, ok := latest[r.DeviceID]; !ok || r.RecordedAt.After(t) {
			latest[r.DeviceID] = r.RecordedAt
			counts[r.DeviceID] = 0
		}
		if r.RecordedAt.Equal(latest[r.DeviceID]) && r.MAC != "" {
			counts[r.DeviceID]++
		}
	}
	return counts, nil
}

// DeleteWifiClientsOlderThan purges raw rows older than cutoff.
func (s *DefaultWifiClientStore) DeleteWifiClientsOlderThan(cutoff time.Time) (int64, error) {
	res := s.DB.Where("recorded_at < ?", cutoff.UTC()).Delete(&types.WifiClient{})
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}

type DefaultWifiSSIDStatStore struct {
	DB *gorm.DB
}

// AddWifiSSIDStats bulk-inserts a tier's worth of new rollup buckets in one
// call, normalizing BucketStart to UTC (see DefaultStatStore.AddStat's
// comment).
func (s *DefaultWifiSSIDStatStore) AddWifiSSIDStats(rows []types.WifiSSIDStat) error {
	if len(rows) == 0 {
		return nil
	}
	for i := range rows {
		rows[i].BucketStart = rows[i].BucketStart.UTC()
	}
	return s.DB.Create(&rows).Error
}

// GetLatestWifiSSIDStatBucketStart is the rollup watermark for one tier
// (internal/wifistats): the newest bucket_start already written for
// granularity, across every device - nil if none yet.
func (s *DefaultWifiSSIDStatStore) GetLatestWifiSSIDStatBucketStart(granularity string) (*time.Time, error) {
	var row types.WifiSSIDStat
	err := s.DB.Where("granularity = ?", granularity).Order("bucket_start DESC").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row.BucketStart, nil
}

// GetEarliestWifiSSIDStatBucketStart returns the oldest bucket_start for a
// tier across every device (nil if none yet) - the coarser tiers' first-run
// start point.
func (s *DefaultWifiSSIDStatStore) GetEarliestWifiSSIDStatBucketStart(granularity string) (*time.Time, error) {
	var row types.WifiSSIDStat
	err := s.DB.Where("granularity = ?", granularity).Order("bucket_start ASC").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &row.BucketStart, nil
}

// GetWifiSSIDStatsInRange returns every device's rollup rows for granularity
// in [from, to) - the next-coarser tier's source read.
func (s *DefaultWifiSSIDStatStore) GetWifiSSIDStatsInRange(granularity string, from, to time.Time) ([]types.WifiSSIDStat, error) {
	rows := []types.WifiSSIDStat{}
	if err := s.DB.Where("granularity = ? AND bucket_start >= ? AND bucket_start < ?",
		granularity, from.UTC(), to.UTC()).
		Order("device_id ASC, ssid ASC, band ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// GetWifiSSIDStatsForDevicesInRange is GetWifiSSIDStatsInRange scoped to a
// device set - the per-SSID timeseries endpoint's read.
func (s *DefaultWifiSSIDStatStore) GetWifiSSIDStatsForDevicesInRange(deviceIDs []int, granularity string, from, to time.Time) ([]types.WifiSSIDStat, error) {
	if len(deviceIDs) == 0 {
		return []types.WifiSSIDStat{}, nil
	}
	rows := []types.WifiSSIDStat{}
	if err := s.DB.Where("device_id IN ? AND granularity = ? AND bucket_start >= ? AND bucket_start < ?",
		deviceIDs, granularity, from.UTC(), to.UTC()).
		Order("bucket_start ASC, ssid ASC, band ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// DeleteWifiSSIDStatsOlderThan purges rollup rows older than cutoff across
// every tier - a single retention knob for the whole per-SSID rollup (see
// internal/cleanup's wifi retention jobs).
func (s *DefaultWifiSSIDStatStore) DeleteWifiSSIDStatsOlderThan(cutoff time.Time) (int64, error) {
	res := s.DB.Where("bucket_start < ?", cutoff.UTC()).Delete(&types.WifiSSIDStat{})
	if res.Error != nil {
		return 0, res.Error
	}
	return res.RowsAffected, nil
}
