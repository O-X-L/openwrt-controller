package types

import "time"

type GeneralSettings struct {
	ID        int       `json:"id" gorm:"column:id;primaryKey"`
	GroupID   int       `json:"group_id" gorm:"column:group_id;uniqueIndex;not null"`
	CreatedAt time.Time `json:"created_at" gorm:"column:created_at"`

	MonitorIntervalSeconds *int `json:"monitor_interval_seconds" gorm:"column:monitor_interval_seconds"`
	StatsRetentionHours    *int `json:"stats_retention_hours" gorm:"column:stats_retention_hours"`

	// Group exists only so AutoMigrate emits the group_id -> groups(id) ON DELETE
	// CASCADE constraint (see Task.Device/Stat.Device), dropping this row with
	// the group.
	Group Group `json:"-" gorm:"foreignKey:GroupID;references:ID;constraint:OnDelete:CASCADE"`
}

// EffectiveGeneralSettings is a fully-resolved result - every field guaranteed
// non-zero. `fallback` (not `gorm`, and deliberately not `default` - that reads
// as "used to initialize an instance", which this isn't) carries each field's
// hardcoded fallback, read via reflection by internal/db's resolver when nothing
// in a group's ancestor chain (including "global") set an override.
type EffectiveGeneralSettings struct {
	MonitorIntervalSeconds int `json:"monitor_interval_seconds" fallback:"60"`
	StatsRetentionHours    int `json:"stats_retention_hours" fallback:"1440"`
}
