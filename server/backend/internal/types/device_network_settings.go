package types

import "time"

// OpenWRT docs: https://openwrt.org/docs/guide-user/network/network_configuration

var (
	APPLY_COMMANDS_NETWORK = []string{"/etc/init.d/network restart && echo ok"} // todo: use "reload" if changes are minimal
)

// DeviceVLANSettings belongs to exactly one DeviceNetworkSettings row (see
// DeviceNetworkSettingsID).
type DeviceVLANSettings struct {
	ID int `json:"id" gorm:"column:id;primaryKey"`

	// DeviceNetworkSettingsID is the has-many side of DeviceNetworkSettings.VLANs;
	// GORM needs an explicit FK column here because a slice association has
	// nothing on the parent side to hang a foreignKey tag off.
	DeviceNetworkSettingsID int `json:"-" gorm:"column:device_network_settings_id;not null;uniqueIndex:idx_vlan_settings_vid"`

	UID string `json:"uid" gorm:"column:uid;not null"` // unique-ID hex
	// VID: 2-4096, unique per settings row; 1 is reserved for the
	// native/untagged VLAN the template hardcodes on swconfig hardware (see
	// VLANRequest's doc comment). Enforced at the API layer, not here.
	VID int `json:"vid" gorm:"column:vid;not null;uniqueIndex:idx_vlan_settings_vid"`

	// Name/Description are controller-side metadata only (never rendered into
	// UCI): a label and note shown in the WebUI. Optional; the WebUI falls back
	// to "VLAN {vid}". UID stays the canonical reference, so renaming is cosmetic.
	Name        string `json:"name,omitempty" gorm:"column:name;not null;default:''"`
	Description string `json:"description,omitempty" gorm:"column:description;not null;default:''"`

	// IPDHCP: default true - the device gets its own address on this VLAN via
	// DHCP (management network); false = no address of its own (dumb bridge).
	// A device's own DeviceStaticIP for this VLAN always wins over either.
	IPDHCP bool `json:"ip_dhcp" gorm:"column:ip_dhcp;not null;default:false"`
}

// UntaggedVLANUID stands for the untagged network wherever a VLAN is
// referenced by uid (not hexadecimal, so it can't collide with a real VLAN's uid).
const UntaggedVLANUID = "untagged"

// DeviceStaticIP is a device-specific static address on one network (never
// group-level). VLANUID is UntaggedVLANUID or the uid of a resolved VLAN - the
// uid (not VID), so changing a VLAN's ID leaves the reference intact. Always
// wins over the group-level DHCP flag.
type DeviceStaticIP struct {
	ID       int      `json:"-" gorm:"column:id;primaryKey"`
	DeviceID int      `json:"-" gorm:"column:device_id;not null;uniqueIndex:idx_static_ip_device_vlan"`
	VLANUID  string   `json:"vlan_uid" gorm:"column:vlan_uid;not null;uniqueIndex:idx_static_ip_device_vlan"`
	Address  string   `json:"address" gorm:"column:address;not null"` // IPv4 CIDR, e.g. 192.168.1.5/24
	Gateway  string   `json:"gateway,omitempty" gorm:"column:gateway"`
	DNS      []string `json:"dns,omitempty" gorm:"column:dns;serializer:json"`

	Device Device `json:"-" gorm:"foreignKey:DeviceID;references:ID;constraint:OnDelete:CASCADE"`
}

// DeviceNetworkMAC is a device-specific MAC override on one network (never
// group-level); VLANUID is UntaggedVLANUID or the uid of a resolved VLAN. When
// set it replaces the device's base MAC (Device.MACAddress) for that network
// only: the base MAC is pinned elsewhere, the override here.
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

	// UntaggedDHCP: default the untagged network gets the device's own address
	// via DHCP (true) or stays a dumb bridge (false); a device's own static IP
	// overrides either. nil = inherit; nothing set anywhere = true.
	UntaggedDHCP *bool `json:"untagged_dhcp" gorm:"column:untagged_dhcp"`

	// VLANsInherit marks a row that only exists for UntaggedDHCP (VLANs not
	// overridden here). Inverse flag so pre-existing rows stay overrides.
	VLANsInherit bool `json:"-" gorm:"column:vlans_inherit;not null;default:false"`

	// VLANs: nil = inherit from the nearest ancestor that sets it; a non-nil
	// empty slice = explicit "no VLANs, don't inherit". Full-replace on Upsert
	// (no partial-patch), same as every other list.
	VLANs []DeviceVLANSettings `json:"vlans" gorm:"foreignKey:DeviceNetworkSettingsID;references:ID;constraint:OnDelete:CASCADE"`

	// Group exists only so AutoMigrate emits the group_id -> groups(id) ON DELETE
	// CASCADE constraint (see Task.Device/Stat.Device), dropping this row and its
	// VLAN rows when the group is deleted.
	Group Group `json:"-" gorm:"foreignKey:GroupID;references:ID;constraint:OnDelete:CASCADE"`
}

// EffectiveDeviceNetworkSettings is the fully-resolved result of walking a
// group's ancestor chain (same shape as EffectiveGeneralSettings). VLANs has
// no scalar "fallback" tag - nothing setting it resolves to an empty list, not
// an error (not using VLANs is a normal state).
type EffectiveDeviceNetworkSettings struct {
	VLANs        []DeviceVLANSettings `json:"vlans"`
	UntaggedDHCP bool                 `json:"untagged_dhcp"`
	// StaticIPs is only filled by the per-device resolve
	// (ResolveEffectiveNetworkSettingsForDevice).
	StaticIPs []DeviceStaticIP `json:"static_ips,omitempty"`
	// NetworkMACs is only filled by the per-device resolve, same as StaticIPs.
	NetworkMACs []DeviceNetworkMAC `json:"network_macs,omitempty"`
}
