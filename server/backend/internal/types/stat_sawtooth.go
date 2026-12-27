package types

import "time"

// SawtoothMetricUptime is the one sawtooth metric stored today: a device's
// uptime (seconds since boot), fed by the heartbeat. Kept as a string
// discriminator (not a dedicated table) so further resetting-counter metrics can
// reuse the StatSawtooth table.
const SawtoothMetricUptime = "uptime"

// StatSawtooth is one turning point of a "sawtooth" series: a value that rises
// monotonically and resets to ~0 on some event (uptime: seconds since boot,
// reset on reboot). The ramp's shape is implied, so only the reset boundaries
// are stored - the peak (last value before) and trough (first after) - plus one
// trailing "current" row updated in place rather than a new row per heartbeat.
// A rarely-rebooting device keeps O(reboots) rows, not one per sample. See
// mqttservice.recordUptimeSawtooth.
type StatSawtooth struct {
	ID         int       `json:"id" gorm:"column:id;primaryKey"`
	DeviceID   int       `json:"device_id" gorm:"column:device_id;not null;index:idx_sawtooth_device_metric"`
	MetricType string    `json:"metric_type" gorm:"column:metric_type;not null;index:idx_sawtooth_device_metric"`
	Value      float64   `json:"value" gorm:"column:value;not null"`
	RecordedAt time.Time `json:"recorded_at" gorm:"column:recorded_at;not null"`

	// Device exists only so AutoMigrate emits device_id -> devices(id) ON DELETE
	// CASCADE (see Stat.Device).
	Device Device `json:"-" gorm:"foreignKey:DeviceID;references:ID;constraint:OnDelete:CASCADE"`
}
