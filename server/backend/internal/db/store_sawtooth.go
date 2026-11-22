package db

import (
	"time"

	"gorm.io/gorm"

	"controller/internal/types"
)

// DefaultSawtoothStore implements db.SawtoothStore - the compressed
// turning-point history of a sawtooth series (types.StatSawtooth).
type DefaultSawtoothStore struct {
	DB *gorm.DB
}

// GetLatest returns the most recent turning point for a device+metric, or
// ErrNotFound if the device has never reported it.
func (s *DefaultSawtoothStore) GetLatest(deviceID int, metricType string) (types.StatSawtooth, error) {
	var row types.StatSawtooth
	if err := s.DB.Where("device_id = ? AND metric_type = ?", deviceID, metricType).
		Order("id DESC").First(&row).Error; err != nil {
		return row, translateNotFound(err)
	}
	return row, nil
}

// List returns a device+metric's whole turning-point history, oldest first
// (what a chart plots).
func (s *DefaultSawtoothStore) List(deviceID int, metricType string) ([]types.StatSawtooth, error) {
	rows := []types.StatSawtooth{}
	if err := s.DB.Where("device_id = ? AND metric_type = ?", deviceID, metricType).
		Order("recorded_at ASC, id ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// Insert appends a new turning point (the first-ever sample, or the trough
// after a reset). at is normalized to UTC for the same SQLite TEXT-comparison
// caveat as DefaultStatStore.AddStat.
func (s *DefaultSawtoothStore) Insert(deviceID int, metricType string, value float64, at time.Time) error {
	row := types.StatSawtooth{DeviceID: deviceID, MetricType: metricType, Value: value, RecordedAt: at.UTC()}
	return s.DB.Create(&row).Error
}

// Update advances an existing row (the trailing "current" row) in place
// instead of appending - the ramp between turning points is implied, so a
// monotonically-rising value only ever moves the current row's value/timestamp.
func (s *DefaultSawtoothStore) Update(id int, value float64, at time.Time) error {
	res := s.DB.Model(&types.StatSawtooth{}).Where("id = ?", id).Updates(map[string]any{
		"value":       value,
		"recorded_at": at.UTC(),
	})
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}
