package types

import "time"

// OpenWRT docs: https://openwrt.org/docs/guide-user/base-system/dropbear

// APPLY_COMMANDS_SSH restarts dropbear so it picks up /etc/config/dropbear.
// Running SSH sessions are their own processes and survive the restart. The
// authorized_keys file needs no restart - dropbear reads it on every login.
var APPLY_COMMANDS_SSH = []string{"/etc/init.d/dropbear restart && echo ok"}

// DeviceSSHSettings are a group's own overrides of the device's SSH server
// (dropbear), in DeviceSystemSettings' shape: one row per group, every field a
// pointer (nil = inherit from the nearest ancestor that sets it) except
// AuthorizedKeys, whose nil slice means the same.
//
// The fallbacks are OpenWrt's own defaults, so a group that sets nothing
// renders the dropbear config a fresh device already has.
//
// Dropbear has no switch for public-key logins: they work whenever a key is in
// /etc/dropbear/authorized_keys. Managing that file with an empty list is how
// key logins are switched off.
type DeviceSSHSettings struct {
	ID        int       `json:"id" gorm:"column:id;primaryKey"`
	GroupID   int       `json:"group_id" gorm:"column:group_id;uniqueIndex;not null"`
	CreatedAt time.Time `json:"created_at" gorm:"column:created_at"`

	Enabled          *bool `json:"enabled" gorm:"column:enabled"`                       // run the SSH server at all; fallback: true
	Port             *int  `json:"port" gorm:"column:port"`                             // 1-65535; fallback: 22
	PasswordAuth     *bool `json:"password_auth" gorm:"column:password_auth"`           // password logins; fallback: true
	RootPasswordAuth *bool `json:"root_password_auth" gorm:"column:root_password_auth"` // password logins as root; fallback: true

	// AuthorizedKeys: nil means inherit; a non-nil, possibly-empty slice is an
	// explicit override that makes the controller manage
	// /etc/dropbear/authorized_keys (an empty list: no key logins). One public
	// key per entry, in authorized_keys format ("ssh-ed25519 AAAA... comment").
	AuthorizedKeys []string `json:"authorized_keys" gorm:"column:authorized_keys;serializer:json"`

	// Group exists only for the ON DELETE CASCADE constraint - see
	// DeviceSystemSettings.Group.
	Group Group `json:"-" gorm:"foreignKey:GroupID;references:ID;constraint:OnDelete:CASCADE"`
}

// EffectiveDeviceSSHSettings is the resolved result of walking a group's
// ancestor chain (see EffectiveDeviceSystemSettings).
type EffectiveDeviceSSHSettings struct {
	Enabled          bool `json:"enabled" fallback:"true"`
	Port             int  `json:"port" fallback:"22"`
	PasswordAuth     bool `json:"password_auth" fallback:"true"`
	RootPasswordAuth bool `json:"root_password_auth" fallback:"true"`

	// AuthorizedKeys stays nil when no group in the chain sets it: then the
	// controller leaves the device's authorized_keys file alone (keys added
	// by hand or before onboarding keep working).
	AuthorizedKeys []string `json:"authorized_keys"`
}
