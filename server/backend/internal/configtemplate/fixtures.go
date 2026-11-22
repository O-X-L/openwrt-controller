package configtemplate

import (
	"controller/internal/config/openwrt_models"
	"controller/internal/types"
)

// Case is a representative "model + resolved settings" combination -
// shared by this package's own unit tests and
// test/configtemplates/gen (scripts/dev/test_integration_device_config_templates.sh's
// real-OpenWRT-container validation), so both exercise exactly the same
// fixtures.
type Case struct {
	Name             string
	Model            openwrt_models.OpenWRTModel
	NetworkSettings  types.EffectiveDeviceNetworkSettings
	SystemSettings   types.EffectiveDeviceSystemSettings
	SSHSettings      types.EffectiveDeviceSSHSettings
	WirelessSettings types.EffectiveDeviceWirelessSettings
}

// Cases covers the main shapes OpenWRTModel's own fields distinguish,
// using openwrt_models.DUMMY rather than a real manufacturer's model -
// real entries (mikrotik.go/tplink.go/ubiquiti.go/zyxel.go) can be
// renamed or discontinued once the product actually ships; DUMMY exists
// specifically so this fixture (and test/e2e/device's fake `ubus call
// system board` response) never breaks when that happens:
//
//   - DSA-style, a single NIC (ModeDSA) - the network template's
//     bridge-vlan branch on a software bridge named "switch".
//   - DSA-style, multiple bridged NICs - same, but the "list ports" lines
//     must emit one entry per NIC.
//   - no-switch-style (neither ModeDSA nor ModeSwitch) - a plain NIC, so
//     the network template emits raw bridges with 802.1Q sub-interfaces.
//   - swconfig-style (ModeSwitch with SwitchPorts) - the network
//     template's dedicated switch/switch_vlan branch.
//
// Network/system/wireless settings are deliberately identical across all
// of them - only the linked Model differs, isolating what actually changes
// per hardware shape.
var Cases = []Case{
	{
		Name:             "dummy-no-switch",
		Model:            mustLookupModel("OWRT-Controller Test AP (default, 1 NIC)"),
		NetworkSettings:  sharedNetworkSettings,
		SystemSettings:   sharedSystemSettings,
		SSHSettings:      sharedSSHSettings,
		WirelessSettings: sharedWirelessSettings,
	},
	{
		Name:             "dummy-dsa-single-nic",
		Model:            mustLookupModel("OWRT-Controller Test AP (DSA, 1 NIC)"),
		NetworkSettings:  sharedNetworkSettings,
		SystemSettings:   sharedSystemSettings,
		SSHSettings:      sharedSSHSettings,
		WirelessSettings: sharedWirelessSettings,
	},
	{
		Name:             "dummy-dsa-multi-nic",
		Model:            mustLookupModel("OWRT-Controller Test AP (DSA, 2 NIC)"),
		NetworkSettings:  sharedNetworkSettings,
		SystemSettings:   sharedSystemSettings,
		SSHSettings:      sharedSSHSettings,
		WirelessSettings: sharedWirelessSettings,
	},
	{
		// Management on VLAN 10 (static, device-specific), untagged and
		// VLAN 20 are dumb bridges - the "AP in a tagged mgmt network" shape.
		Name:             "dummy-dsa-static-vlan-mgmt",
		Model:            mustLookupModel("OWRT-Controller Test AP (DSA, 1 NIC)"),
		NetworkSettings:  staticMgmtNetworkSettings,
		SystemSettings:   sharedSystemSettings,
		SSHSettings:      sharedSSHSettings,
		WirelessSettings: sharedWirelessSettings,
	},
	{
		Name:             "dummy-swconfig-switch",
		Model:            mustLookupModel("OWRT-Controller Test AP (swconfig)"),
		NetworkSettings:  sharedNetworkSettings,
		SystemSettings:   sharedSystemSettings,
		SSHSettings:      sharedSSHSettings,
		WirelessSettings: sharedWirelessSettings,
	},
}

func mustLookupModel(model string) openwrt_models.OpenWRTModel {
	cfg, ok := openwrt_models.Lookup(model)
	if !ok {
		panic("configtemplate: fixture references unknown model " + model)
	}
	return cfg
}

var sharedNetworkSettings = types.EffectiveDeviceNetworkSettings{
	UntaggedDHCP: true,
	VLANs: []types.DeviceVLANSettings{
		{UID: "a1b2c3", VID: 10}, // "guest"
		{UID: "d4e5f6", VID: 20}, // "iot"
	},
}

var staticMgmtNetworkSettings = types.EffectiveDeviceNetworkSettings{
	UntaggedDHCP: false,
	VLANs: []types.DeviceVLANSettings{
		{UID: "a1b2c3", VID: 10},
		{UID: "d4e5f6", VID: 20},
	},
	StaticIPs: []types.DeviceStaticIP{
		{VLANUID: "a1b2c3", Address: "10.0.10.5/24", Gateway: "10.0.10.1", DNS: []string{"10.0.10.1", "1.1.1.1"}},
	},
}

var sharedSystemSettings = types.EffectiveDeviceSystemSettings{
	Timezone:             "UTC",
	TimezoneName:         "UTC",
	URandomSeedFile:      "0",
	RequireConsoleLogin:  false,
	SyslogForwarding:     true,
	SyslogProtocol:       "udp",
	SyslogServerIP:       "10.0.0.1",
	SyslogServerPort:     514,
	SyslogTCPTrailerNull: false,
	LogLevelKernel:       8,
	LogLevelCron:         7,
	Timeservers:          []string{"0.openwrt.pool.ntp.org", "1.openwrt.pool.ntp.org"},
}

// sharedSSHSettings differs from OpenWrt's defaults in every field but
// Enabled, so a value that does not make it into the file is noticed.
var sharedSSHSettings = types.EffectiveDeviceSSHSettings{
	Enabled:          true,
	Port:             2222,
	PasswordAuth:     false,
	RootPasswordAuth: false,
	AuthorizedKeys:   []string{"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl admin@example"},
}

var sharedWirelessSettings = types.EffectiveDeviceWirelessSettings{
	CountryCode:    "DE",
	LogLevel:       2,
	Wifi2GChannels: []int{1, 6, 11},
	EffectiveUsteerSettings: types.EffectiveUsteerSettings{
		UsteerEnabled: true, UsteerLoadBalancingThreshold: 10, UsteerBandSteeringThreshold: 15,
		UsteerRoamScanSNR: -65, UsteerRoamTriggerSNR: -75, UsteerSignalDiffThreshold: 8,
	},
	WIFIs: []types.DeviceWirelessWIFISettings{
		{
			UID: "1a2b3c", SSID: "Guest", // tagged onto the "guest" VLAN above
			Usteer:         boolPtr(false), // the one network that does not take part in roaming
			NetworkVLANUID: strPtr("a1b2c3"),
			Encryption:     strPtr("sae-mixed"), Key: "guest-hunter2",
		},
		{
			UID: "4d5e6f", SSID: "Main", // untagged
			NetworkUntagged: boolPtr(true),
			Encryption:      strPtr("sae-mixed"), Key: "main-hunter2",
		},
	},
}

func intPtr(v int) *int       { return &v }
func strPtr(v string) *string { return &v }
func boolPtr(v bool) *bool    { return &v }
