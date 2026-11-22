package types

import "time"

// OpenWRT docs: https://openwrt.org/docs/guide-user/network/wifi/basic

// APPLY_COMMANDS_WIRELESS is the minimal apply for a wireless-only change:
// `wifi reload` re-reads /etc/config/wireless and (re)starts just the radios,
// without touching the wired network. deviceconfig.ApplyCommands wraps it in a
// guard so it only runs when /etc/config/wireless changed AND /etc/config/
// network did not (a `network restart` already re-reads the wireless config).
var APPLY_COMMANDS_WIRELESS = []string{"wifi reload && echo ok"}

// DeviceWirelessWIFISettings is one SSID/AP definition, belonging to
// exactly one DeviceWirelessSettings row (see DeviceWirelessSettingsID).
// Unlike DeviceWirelessSettings' own fields, a WIFI entry's fields aren't
// independently resolved up the group-inheritance chain - the WIFIs list
// as a whole either comes from this group or is inherited wholesale from
// an ancestor (same "nil = inherit, non-nil = full replace" rule as every
// other list here). SSID/Key are the only two fields with no fallback,
// matching OpenWRT itself: an AP with no SSID isn't a valid config.
type DeviceWirelessWIFISettings struct {
	ID int `json:"id" gorm:"column:id;primaryKey"`

	// DeviceWirelessSettingsID is the has-many side of
	// DeviceWirelessSettings.WIFIs - see DeviceVLANSettings' identical
	// pattern for why this needs its own explicit FK column.
	DeviceWirelessSettingsID int `json:"-" gorm:"column:device_wireless_settings_id;not null;index"`

	UID string `json:"uid" gorm:"column:uid;not null"` // unique-ID hex

	Wifi2G *bool `json:"wifi_2g" gorm:"column:wifi_2g"` // fallback: true
	Wifi5G *bool `json:"wifi_5g" gorm:"column:wifi_5g"` // fallback: true
	Wifi6G *bool `json:"wifi_6g" gorm:"column:wifi_6g"` // fallback: true

	// Usteer: whether this network takes part in client steering between the
	// access points (see device_usteer_settings.go); fallback: true.
	Usteer *bool `json:"usteer" gorm:"column:usteer"`

	NetworkUntagged *bool `json:"network_untagged" gorm:"column:network_untagged"` // fallback: false
	// NetworkVLANUID is the uid (not a DB foreign key) of an entry in this
	// group's own effective DeviceNetworkSettings.VLANs - required if
	// NetworkUntagged is false. By uid rather than VID so that changing a
	// VLAN's ID doesn't orphan the reference. Validated against the resolved
	// VLAN list at write-time (see internal/apiserver/settings's wireless
	// PUT handler) - Vision.md's "network-vlan required if referenced/used
	// in wireless-config" constraint.
	NetworkVLANUID *string `json:"network_vlan_uid" gorm:"column:network_vlan_uid"`
	Isolate        *bool   `json:"isolate" gorm:"column:isolate"` // fallback: true

	SSID       string  `json:"ssid" gorm:"column:ssid;not null"`    // required
	Hidden     *bool   `json:"hidden" gorm:"column:hidden"`         // fallback: false
	Encryption *string `json:"encryption" gorm:"column:encryption"` // fallback: sae-mixed; valid values: none, psk, psk2, psk-mixed, sae, sae-mixed (see https://openwrt.org/docs/guide-user/network/wifi/basic#encryption_modes; no external-IDP types for now - only keys)
	Key        string  `json:"key" gorm:"column:key"`               // required IF encryption != none

	MACFilterType *string  `json:"mac_filter_type" gorm:"column:mac_filter_type"`                 // fallback: disable; valid options: disable, allow, deny
	MACFilterList []string `json:"mac_filter_list" gorm:"column:mac_filter_list;serializer:json"` // fallback: nil; each entry has to be a valid mac-address
}

type DeviceWirelessSettings struct {
	ID        int       `json:"id" gorm:"column:id;primaryKey"`
	GroupID   int       `json:"group_id" gorm:"column:group_id;uniqueIndex;not null"`
	CreatedAt time.Time `json:"created_at" gorm:"column:created_at"`

	CountryCode *string `json:"country_code" gorm:"column:country_code"` // valid ISO country code; required
	LogLevel    *int    `json:"log_level" gorm:"column:log_level"`       // 0-4; fallback: 2

	Wifi2GDisabled *bool   `json:"wifi_2g_disabled" gorm:"column:wifi_2g_disabled"`                 // fallback: false
	Wifi2GHTMode   *string `json:"wifi_2g_ht_mode" gorm:"column:wifi_2g_ht_mode"`                   // fallback: nil
	Wifi2GChannels []int   `json:"wifi_2g_channels" gorm:"column:wifi_2g_channels;serializer:json"` // fallback: nil; valid range: 1-14

	Wifi5GDisabled *bool   `json:"wifi_5g_disabled" gorm:"column:wifi_5g_disabled"`
	Wifi5GHTMode   *string `json:"wifi_5g_ht_mode" gorm:"column:wifi_5g_ht_mode"`
	Wifi5GChannels []int   `json:"wifi_5g_channels" gorm:"column:wifi_5g_channels;serializer:json"` // valid range: 32-177

	Wifi6GDisabled *bool   `json:"wifi_6g_disabled" gorm:"column:wifi_6g_disabled"`
	Wifi6GHTMode   *string `json:"wifi_6g_ht_mode" gorm:"column:wifi_6g_ht_mode"`
	Wifi6GChannels []int   `json:"wifi_6g_channels" gorm:"column:wifi_6g_channels;serializer:json"` // valid range: 1-233

	// Usteer settings are a sub-option of the wireless settings, see
	// device_usteer_settings.go.
	UsteerSettings

	// WIFIs is nil when this group doesn't override the WIFI/SSID list at
	// all (inherit from the nearest ancestor that does) - same convention
	// as DeviceNetworkSettings.VLANs.
	WIFIs []DeviceWirelessWIFISettings `json:"wifis" gorm:"foreignKey:DeviceWirelessSettingsID;references:ID;constraint:OnDelete:CASCADE"`

	// WIFIsInherit records whether WIFIs is nil because this row inherits
	// the list (true) rather than overriding it with an explicitly-empty
	// list (false) - same purpose as DeviceNetworkSettings.VLANsInherit:
	// GORM's Preload turns an absent has-many into an empty (non-nil) slice,
	// so the DB can't tell "inherit" from "empty override" from the rows
	// alone. Not serialized to JSON.
	WIFIsInherit bool `json:"-" gorm:"column:wifis_inherit;not null;default:false"`

	// Group is never populated/queried by application code - it exists
	// purely so AutoMigrate emits a real group_id -> groups(id) ON DELETE
	// CASCADE constraint, matching this codebase's established convention
	// for a device-side FK (see Task.Device / Stat.Device's doc comments):
	// deleting a group automatically drops its one DeviceWirelessSettings
	// row (and, via the WIFIs association above, its WIFI rows) with it,
	// no manual cascade code needed.
	Group Group `json:"-" gorm:"foreignKey:GroupID;references:ID;constraint:OnDelete:CASCADE"`
}

// EffectiveDeviceWirelessSettings is the fully-resolved result of walking a
// group's ancestor chain. CountryCode has no fallback tag - required, but
// nothing in this layer enforces that (see Roadmap.md's B6: a real
// required-field constraint belongs to that layer, not this one); resolving
// to "" here just means "wireless isn't configured for this group," a
// legitimate state. The *Channels fields have no fallback tag either -
// nothing in the chain setting them resolves to nil (auto channel select),
// not an error.
type EffectiveDeviceWirelessSettings struct {
	CountryCode string `json:"country_code" fallback:""`
	LogLevel    int    `json:"log_level" fallback:"2"`

	Wifi2GDisabled bool   `json:"wifi_2g_disabled" fallback:"false"`
	Wifi2GHTMode   string `json:"wifi_2g_ht_mode" fallback:""`
	Wifi2GChannels []int  `json:"wifi_2g_channels"`

	Wifi5GDisabled bool   `json:"wifi_5g_disabled" fallback:"false"`
	Wifi5GHTMode   string `json:"wifi_5g_ht_mode" fallback:""`
	Wifi5GChannels []int  `json:"wifi_5g_channels"`

	Wifi6GDisabled bool   `json:"wifi_6g_disabled" fallback:"false"`
	Wifi6GHTMode   string `json:"wifi_6g_ht_mode" fallback:""`
	Wifi6GChannels []int  `json:"wifi_6g_channels"`

	EffectiveUsteerSettings

	WIFIs []DeviceWirelessWIFISettings `json:"wifis"`
}
