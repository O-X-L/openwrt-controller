package types

import "time"

// OpenWRT docs: https://openwrt.org/docs/guide-user/network/network_configuration

var (
	APPLY_COMMANDS_NETWORK = []string{"/etc/init.d/network restart && echo ok"} // todo: use "reload" if changes are minimal
)

// DeviceVLANSettings belongs to exactly one DeviceNetworkSettings row - see
// its DeviceNetworkSettingsID doc comment.
type DeviceVLANSettings struct {
	ID int `json:"id" gorm:"column:id;primaryKey"`

	// DeviceNetworkSettingsID is the has-many side of DeviceNetworkSettings.
	// VLANs: GORM needs an explicit FK column here (unlike a scalar field,
	// a slice association has nothing to hang a foreignKey tag off on the
	// parent side alone).
	DeviceNetworkSettingsID int `json:"-" gorm:"column:device_network_settings_id;not null;uniqueIndex:idx_vlan_settings_vid"`

	UID string `json:"uid" gorm:"column:uid;not null"` // unique-ID hex
	// VID: 2-4096, unique per settings row - 1 is reserved for the
	// native/untagged VLAN the network config template hardcodes on
	// swconfig-style hardware (see internal/apiserver/settings.
	// VLANRequest's doc comment); enforced at the API layer
	// (VLANRequest.VID's validate tag), not here.
	VID int `json:"vid" gorm:"column:vid;not null;uniqueIndex:idx_vlan_settings_vid"`

	// Name/Description are controller-side metadata only (never rendered into
	// UCI): a human-readable label and a longer note, shown in the WebUI.
	// Optional - empty means "no name", and the WebUI falls back to "VLAN
	// {vid}". The UID stays the canonical reference, so renaming is cosmetic.
	Name        string `json:"name,omitempty" gorm:"column:name;not null;default:''"`
	Description string `json:"description,omitempty" gorm:"column:description;not null;default:''"`

	// IPDHCP: by default the device gets its own address on this VLAN via
	// DHCP (a management network). false = no address of its own here (a
	// dumb bridge). A device's own DeviceStaticIP for this VLAN always
	// wins over either.
	IPDHCP bool `json:"ip_dhcp" gorm:"column:ip_dhcp;not null;default:false"`
}

// UntaggedVLANUID stands for the untagged network wherever a VLAN is
// referenced by uid (it is not hexadecimal, so it can never collide with a
// real VLAN's uid).
const UntaggedVLANUID = "untagged"

// DeviceStaticIP is a device-specific static address on one network of that
// device (never group-level). VLANUID is UntaggedVLANUID or the uid of one
// of the device's resolved VLANs - the uid, not the VID, so changing a
// VLAN's ID leaves the reference intact. Always wins over the network's
// group-level DHCP flag.
type DeviceStaticIP struct {
	ID       int      `json:"-" gorm:"column:id;primaryKey"`
	DeviceID int      `json:"-" gorm:"column:device_id;not null;uniqueIndex:idx_static_ip_device_vlan"`
	VLANUID  string   `json:"vlan_uid" gorm:"column:vlan_uid;not null;uniqueIndex:idx_static_ip_device_vlan"`
	Address  string   `json:"address" gorm:"column:address;not null"` // IPv4 CIDR, e.g. 192.168.1.5/24
	Gateway  string   `json:"gateway,omitempty" gorm:"column:gateway"`
	DNS      []string `json:"dns,omitempty" gorm:"column:dns;serializer:json"`

	Device Device `json:"-" gorm:"foreignKey:DeviceID;references:ID;constraint:OnDelete:CASCADE"`
}

// DeviceNetworkMAC is a device-specific MAC override on one network of that
// device (never group-level). VLANUID is UntaggedVLANUID or the uid of one
// of the device's resolved VLANs - the uid, not the VID, like a static IP.
// When set it replaces the device's base MAC (types.Device.MACAddress) for
// that network only: the base MAC is pinned on every other addressed
// interface, and on this one the override is pinned instead.
type DeviceNetworkMAC struct {
	ID       int    `json:"-" gorm:"column:id;primaryKey"`
	DeviceID int    `json:"-" gorm:"column:device_id;not null;uniqueIndex:idx_network_mac_device_vlan"`
	VLANUID  string `json:"vlan_uid" gorm:"column:vlan_uid;not null;uniqueIndex:idx_network_mac_device_vlan"`
	MAC      string `json:"mac" gorm:"column:mac;not null"` // lowercase colon-separated, e.g. 2c:c8:1b:ac:3f:c2

	Device Device `json:"-" gorm:"foreignKey:DeviceID;references:ID;constraint:OnDelete:CASCADE"`
}

type DeviceNetworkSettings struct {
	ID        int       `json:"id" gorm:"column:id;primaryKey"`
	GroupID   int       `json:"group_id" gorm:"column:group_id;uniqueIndex;not null"`
	CreatedAt time.Time `json:"created_at" gorm:"column:created_at"`

	// UntaggedDHCP: by default the untagged network gets the device's own
	// address via DHCP (true) or stays a dumb bridge (false); a device's
	// own static IP overrides either. nil = inherit; nothing set anywhere = true.
	UntaggedDHCP *bool `json:"untagged_dhcp" gorm:"column:untagged_dhcp"`

	// VLANsInherit marks a row that only exists for UntaggedDHCP: VLANs
	// are not overridden here. (Inverse flag so rows written before this
	// column existed stay overrides.)
	VLANsInherit bool `json:"-" gorm:"column:vlans_inherit;not null;default:false"`

	// VLANs is nil when this group doesn't override the VLAN list at all
	// (inherit from the nearest ancestor that does) - an explicitly-empty
	// list ("no VLANs here, and don't inherit any either") is a non-nil
	// empty slice, matching every other settings kind's "nil = inherit"
	// convention. Full-replace on Upsert, same as every other list here -
	// there is no partial-patch of individual VLAN entries.
	VLANs []DeviceVLANSettings `json:"vlans" gorm:"foreignKey:DeviceNetworkSettingsID;references:ID;constraint:OnDelete:CASCADE"`

	// Group is never populated/queried by application code - it exists
	// purely so AutoMigrate emits a real group_id -> groups(id) ON DELETE
	// CASCADE constraint, matching this codebase's established convention
	// for a device-side FK (see Task.Device / Stat.Device's doc comments):
	// deleting a group automatically drops its one DeviceNetworkSettings
	// row (and, via the VLANs association above, its VLAN rows) with it,
	// no manual cascade code needed.
	Group Group `json:"-" gorm:"foreignKey:GroupID;references:ID;constraint:OnDelete:CASCADE"`
}

// EffectiveDeviceNetworkSettings is the fully-resolved result of walking a
// group's ancestor chain, same shape as EffectiveGeneralSettings. VLANs has
// no scalar "fallback" tag - nothing anywhere in the chain setting it
// resolves to an empty list, not an error (a group legitimately not using
// VLANs at all is a normal, expected state).
type EffectiveDeviceNetworkSettings struct {
	VLANs        []DeviceVLANSettings `json:"vlans"`
	UntaggedDHCP bool                 `json:"untagged_dhcp"`
	// StaticIPs is only filled by the per-device resolve
	// (ResolveEffectiveNetworkSettingsForDevice).
	StaticIPs []DeviceStaticIP `json:"static_ips,omitempty"`
	// NetworkMACs is only filled by the per-device resolve
	// (ResolveEffectiveNetworkSettingsForDevice), same as StaticIPs.
	NetworkMACs []DeviceNetworkMAC `json:"network_macs,omitempty"`
}
