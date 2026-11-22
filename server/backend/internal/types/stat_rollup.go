package types

import "time"

// StatRollup is one pre-aggregated {sum,count,min,max}-per-field bucket for
// one device+monitor_type+granularity - Roadmap.md's B9, the multi-tier
// cascading rollup a graph-over-time view is built on. Same
// value_json-blob convention Stat/Task already use: the JSON object itself
// (a map[string]monitor.FieldAcc, kept as a plain string - see
// monitor.MarshalFieldAccs/ParseFieldAccs) is the source of truth, never
// unmarshaled back into structured columns.
//
// Granularity is one of internal/statrollup.Tiers' own Granularity values
// ("5m"/"1h"/"1d") - each tier is fed by the tier directly below it (5m
// reads raw stats; 1h reads 5m rollups; 1d reads 1h rollups), never raw
// data more than one tier removed.
type StatRollup struct {
	ID          int       `json:"id" gorm:"column:id;primaryKey"`
	DeviceID    int       `json:"device_id" gorm:"column:device_id;not null;uniqueIndex:idx_stat_rollups_unique"`
	MonitorType string    `json:"monitor_type" gorm:"column:monitor_type;not null;uniqueIndex:idx_stat_rollups_unique"`
	Granularity string    `json:"granularity" gorm:"column:granularity;not null;uniqueIndex:idx_stat_rollups_unique"`
	BucketStart time.Time `json:"bucket_start" gorm:"column:bucket_start;not null;uniqueIndex:idx_stat_rollups_unique"`
	ValueJSON   string    `json:"value" gorm:"column:value_json;not null"`
	CreatedAt   time.Time `json:"created_at" gorm:"column:created_at"`

	// Device exists purely so AutoMigrate emits the device_id ->
	// devices(id) ON DELETE CASCADE constraint - see Task.Device's doc
	// comment for why this needs a real association, not just the column.
	Device Device `json:"-" gorm:"foreignKey:DeviceID;references:ID;constraint:OnDelete:CASCADE"`
}
