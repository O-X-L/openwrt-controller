package types

import "time"

// Stat is one recorded value of a monitoring-task (internal/monitor.Tasks) for
// one device - see Vision.md "Gathering device-stats". Written by
// mqttservice.HandleTaskResponse once a scheduled monitoring-task finishes; read
// by the last-N-values API (internal/apiserver/stat).
//
// Doubles as the GORM model for "stats" (see internal/db), same
// explicit-gorm-tag rationale as Device/Task.
type Stat struct {
	ID          int    `json:"id" gorm:"column:id;primaryKey;index:idx_stats_device_type_id,priority:3"`
	DeviceID    int    `json:"device_id" gorm:"column:device_id;not null;index:idx_stats_device_type;index:idx_stats_device_type_id,priority:1"`
	MonitorType string `json:"monitor_type" gorm:"column:monitor_type;not null;index:idx_stats_device_type;index:idx_stats_device_type_id,priority:2"`
	// ValueJSON is a JSON object string (internal/monitor.Parse's output, e.g.
	// {"load1":0.15,...}), kept as a plain string and re-serialized as-is, same
	// convention as Task.EventsJSON.
	ValueJSON  string    `json:"value" gorm:"column:value_json;not null"`
	RecordedAt time.Time `json:"recorded_at" gorm:"column:recorded_at;not null;index"`

	// Device exists only so AutoMigrate emits the device_id -> devices(id) ON
	// DELETE CASCADE constraint (see Task.Device's doc comment).
	Device Device `json:"-" gorm:"foreignKey:DeviceID;references:ID;constraint:OnDelete:CASCADE"`
}
