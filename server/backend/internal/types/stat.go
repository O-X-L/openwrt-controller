package types

import "time"

// Stat is one recorded value of a monitoring-task (internal/monitor.Tasks)
// for one device - see Vision.md's "Gathering device-stats": "The
// structured stats should be stored inside the DB". Written by
// mqttservice.HandleTaskResponse once a scheduled monitoring-task finishes,
// read back by the last-N-values API (internal/apiserver/stat).
//
// Doubles as the GORM model for the "stats" table (see internal/db) - same
// explicit-gorm-tag rationale as Device/Task.
type Stat struct {
	ID          int    `json:"id" gorm:"column:id;primaryKey"`
	DeviceID    int    `json:"device_id" gorm:"column:device_id;not null;index:idx_stats_device_type"`
	MonitorType string `json:"monitor_type" gorm:"column:monitor_type;not null;index:idx_stats_device_type"`
	// ValueJSON is a JSON object string (internal/monitor.Parse's output,
	// e.g. {"load1":0.15,"load5":0.1,"load15":0.05}) - kept as a plain
	// string and re-serialized as-is rather than unmarshaled back into a
	// Go value, same convention as Task.EventsJSON.
	ValueJSON  string    `json:"value" gorm:"column:value_json;not null"`
	RecordedAt time.Time `json:"recorded_at" gorm:"column:recorded_at;not null;index"`

	// Device exists purely so AutoMigrate emits the device_id ->
	// devices(id) ON DELETE CASCADE constraint - see Task.Device's doc
	// comment for why this needs a real association, not just the column.
	Device Device `json:"-" gorm:"foreignKey:DeviceID;references:ID;constraint:OnDelete:CASCADE"`
}
