package types

import "time"

// WifiClient is one connected Wi-Fi client of one device at one sample,
// reported by the wifi-clients monitoring task (parsed per SSID×band by
// monitor.ParseWifiClientsDetail). Raw, short-lived source for per-SSID
// client-count charts (via internal/wifistats) and later per-client tracking
// (Roadmap.md B14). MAC is the raw address or a short hash, per
// config.GetWifiClientMACHashing.
type WifiClient struct {
	ID         int       `json:"id" gorm:"column:id;primaryKey"`
	DeviceID   int       `json:"device_id" gorm:"column:device_id;not null;index:idx_wifi_clients_device_time"`
	SSID       string    `json:"ssid" gorm:"column:ssid;not null"`
	Band       string    `json:"band" gorm:"column:band;not null"` // "2g" | "5g" | "6g"
	MAC        string    `json:"mac" gorm:"column:mac;not null"`   // raw or hashed (see above)
	Signal     int       `json:"signal" gorm:"column:signal;not null"` // dBm, negative
	RecordedAt time.Time `json:"recorded_at" gorm:"column:recorded_at;not null;index:idx_wifi_clients_device_time"`

	// Device exists only so AutoMigrate emits device_id -> devices(id) ON DELETE
	// CASCADE (same convention as Stat/Task).
	Device Device `json:"-" gorm:"foreignKey:DeviceID;references:ID;constraint:OnDelete:CASCADE"`
}

// WifiSSIDStat is one pre-aggregated bucket of a device's per-SSID×band client
// counts/signal - the 3-tier (5m/1h/1d) rollup built from WifiClient by
// internal/wifistats, mirroring StatRollup. Unlike StatRollup there's no
// MonitorType column: the metric is always wifi-clients, and SSID/Band carry
// the categorical dimension.
//
// ValueJSON is a monitor.FieldAcc map kept as a plain string (see
// monitor.MarshalFieldAccs/ParseFieldAccs) with two fields: "count" (clients on
// that SSID×band per sample) and "signal" (dBm per client). Same blob convention
// as Stat/Task.
type WifiSSIDStat struct {
	ID          int       `json:"id" gorm:"column:id;primaryKey"`
	DeviceID    int       `json:"device_id" gorm:"column:device_id;not null;uniqueIndex:idx_wifi_ssid_stats_unique"`
	SSID        string    `json:"ssid" gorm:"column:ssid;not null;uniqueIndex:idx_wifi_ssid_stats_unique"`
	Band        string    `json:"band" gorm:"column:band;not null;uniqueIndex:idx_wifi_ssid_stats_unique"`
	Granularity string    `json:"granularity" gorm:"column:granularity;not null;uniqueIndex:idx_wifi_ssid_stats_unique"`
	BucketStart time.Time `json:"bucket_start" gorm:"column:bucket_start;not null;uniqueIndex:idx_wifi_ssid_stats_unique"`
	ValueJSON   string    `json:"value" gorm:"column:value_json;not null"`
	CreatedAt   time.Time `json:"created_at" gorm:"column:created_at"`

	// Device exists only so AutoMigrate emits device_id -> devices(id) ON DELETE
	// CASCADE.
	Device Device `json:"-" gorm:"foreignKey:DeviceID;references:ID;constraint:OnDelete:CASCADE"`
}
