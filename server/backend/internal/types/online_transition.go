package types

import "time"

// OnlineTransition is one offline period for a device - the history half of
// Roadmap.md B11 (Device.Online/LastOnlineChangeAt is the current-state half).
// One row per period, not per event: opened (WentOfflineAt set, CameBackOnlineAt
// nil) when a device goes offline, closed (CameBackOnlineAt set) when it
// returns - so "offline during window Y?" is a trivial range query, and a nil
// CameBackOnlineAt means offline right now.
//
// Doubles as the GORM model for "online_transitions" (see internal/db), same
// explicit-gorm-tag rationale as Device/Task/Stat.
type OnlineTransition struct {
	ID               int        `json:"id" gorm:"column:id;primaryKey"`
	DeviceID         int        `json:"device_id" gorm:"column:device_id;not null;index"`
	WentOfflineAt    time.Time  `json:"went_offline_at" gorm:"column:went_offline_at;not null;index"`
	CameBackOnlineAt *time.Time `json:"came_back_online_at,omitempty" gorm:"column:came_back_online_at;index"`

	// Device exists only so AutoMigrate emits the device_id -> devices(id) ON
	// DELETE CASCADE constraint (see Task.Device's doc comment).
	Device Device `json:"-" gorm:"foreignKey:DeviceID;references:ID;constraint:OnDelete:CASCADE"`
}
