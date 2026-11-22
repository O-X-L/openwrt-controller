package types

import "time"

// SawtoothMetricUptime is the one sawtooth metric stored today: a device's
// uptime (seconds since boot), fed by the heartbeat. Kept as a string
// discriminator column (not a dedicated table) so further resetting-counter
// metrics can reuse the same StatSawtooth table later.
const SawtoothMetricUptime = "uptime"

// StatSawtooth is one turning point of a "sawtooth" series: a value that
// rises monotonically over time (uptime: seconds since boot, at exactly one
// second per wall-second) and resets to ~0 on some event (a reboot). Because
// the ramp's shape is implied, only the reset boundaries need storing - the
// peak (the last value before the reset) and the trough (the first value
// after) - plus one trailing "current" row that is updated in place instead
// of a new row per heartbeat. A device that reboots rarely therefore keeps
// O(reboots) rows, not one per sample. See mqttservice.recordUptimeSawtooth.
type StatSawtooth struct {
	ID         int       `json:"id" gorm:"column:id;primaryKey"`
	DeviceID   int       `json:"device_id" gorm:"column:device_id;not null;index:idx_sawtooth_device_metric"`
	MetricType string    `json:"metric_type" gorm:"column:metric_type;not null;index:idx_sawtooth_device_metric"`
	Value      float64   `json:"value" gorm:"column:value;not null"`
	RecordedAt time.Time `json:"recorded_at" gorm:"column:recorded_at;not null"`

	// Device exists purely so AutoMigrate emits device_id -> devices(id)
	// ON DELETE CASCADE - same convention as Stat/Task (see Stat.Device's
	// doc comment).
	Device Device `json:"-" gorm:"foreignKey:DeviceID;references:ID;constraint:OnDelete:CASCADE"`
}
