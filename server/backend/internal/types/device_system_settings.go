package types

import "time"

// OpenWRT docs: https://openwrt.org/docs/guide-user/base-system/system_configuration

var (
	APPLY_COMMANDS_SYSTEM = []string{"/etc/init.d/system reload && echo ok"}
)

// DeviceSystemSettings mirrors GeneralSettings' shape: one row per group,
// every field a pointer (nil = "not overridden here, inherit from the
// nearest ancestor that sets it") except Timeservers, whose own nil-slice
// zero value already means the same thing.
type DeviceSystemSettings struct {
	ID        int       `json:"id" gorm:"column:id;primaryKey"`
	GroupID   int       `json:"group_id" gorm:"column:group_id;uniqueIndex;not null"`
	CreatedAt time.Time `json:"created_at" gorm:"column:created_at"`

	Timezone            *string `json:"timezone" gorm:"column:timezone"`                           // timezone-code; fallback: UTC
	TimezoneName        *string `json:"timezone_name" gorm:"column:timezone_name"`                 // timezone-name; fallback: UTC
	URandomSeedFile     *string `json:"urandom_seed_file" gorm:"column:urandom_seed_file"`         // fallback: 0
	RequireConsoleLogin *bool   `json:"require_console_login" gorm:"column:require_console_login"` // fallback: false

	SyslogForwarding     *bool   `json:"syslog_forwarding" gorm:"column:syslog_forwarding"`             // fallback: false (server-ip has to be defined)
	SyslogProtocol       *string `json:"syslog_protocol" gorm:"column:syslog_protocol"`                 // udp or tcp; fallback: udp
	SyslogServerIP       *string `json:"syslog_server_ip" gorm:"column:syslog_server_ip"`               // should be valid IP or DNS
	SyslogServerPort     *int    `json:"syslog_server_port" gorm:"column:syslog_server_port"`           // should be valid port; fallback: 514
	SyslogPrefix         *string `json:"syslog_prefix" gorm:"column:syslog_prefix"`                     // fallback: nil
	SyslogTCPTrailerNull *bool   `json:"syslog_tcp_trailer_null" gorm:"column:syslog_tcp_trailer_null"` // fallback: false

	LogLevelKernel *int `json:"log_level_kernel" gorm:"column:log_level_kernel"` // 1-8; fallback: 8
	LogLevelCron   *int `json:"log_level_cron" gorm:"column:log_level_cron"`     // 4-9; fallback: 7

	// Timeservers: nil means inherit (same convention as
	// DeviceNetworkSettings.VLANs); a non-nil, possibly-empty slice is an
	// explicit override. Stored as a JSON column - GORM has no native
	// slice-of-string column type.
	Timeservers []string `json:"timeservers" gorm:"column:timeservers;serializer:json"` // should be valid domains; fallback: [0-3].openwrt.pool.ntp.org

	// Group is never populated/queried by application code - it exists
	// purely so AutoMigrate emits a real group_id -> groups(id) ON DELETE
	// CASCADE constraint, matching this codebase's established convention
	// for a device-side FK (see Task.Device / Stat.Device's doc comments):
	// deleting a group automatically drops its one DeviceSystemSettings row
	// with it, no manual cascade code needed.
	Group Group `json:"-" gorm:"foreignKey:GroupID;references:ID;constraint:OnDelete:CASCADE"`
}

// EffectiveDeviceSystemSettings is the fully-resolved result of walking a
// group's ancestor chain - every scalar field is guaranteed non-zero (see
// GeneralSettings' EffectiveGeneralSettings doc comment for the `fallback`
// tag convention this follows). Timeservers has no scalar fallback tag -
// its multi-value default lives as a literal in the resolver instead, since
// a struct tag can't cleanly hold a list.
type EffectiveDeviceSystemSettings struct {
	Timezone            string `json:"timezone" fallback:"UTC"`
	TimezoneName        string `json:"timezone_name" fallback:"UTC"`
	URandomSeedFile     string `json:"urandom_seed_file" fallback:"0"`
	RequireConsoleLogin bool   `json:"require_console_login" fallback:"false"`

	SyslogForwarding     bool   `json:"syslog_forwarding" fallback:"false"`
	SyslogProtocol       string `json:"syslog_protocol" fallback:"udp"`
	SyslogServerIP       string `json:"syslog_server_ip" fallback:""`
	SyslogServerPort     int    `json:"syslog_server_port" fallback:"514"`
	SyslogPrefix         string `json:"syslog_prefix" fallback:""`
	SyslogTCPTrailerNull bool   `json:"syslog_tcp_trailer_null" fallback:"false"`

	LogLevelKernel int `json:"log_level_kernel" fallback:"8"`
	LogLevelCron   int `json:"log_level_cron" fallback:"7"`

	Timeservers []string `json:"timeservers"`
}
