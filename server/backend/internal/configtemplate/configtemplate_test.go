package configtemplate

import (
	"strings"
	"testing"

	"controller/internal/config/openwrt_models"
	"controller/internal/types"
)

// testMAC is the device base MAC the network-rendering tests render with -
// a real-world-looking value so MAC derivation (base + VID) is meaningful.
const testMAC = "2c:c8:1b:ac:3f:c2"

// TestRenderAllCasesSucceeds is the actual point of this package: every
// representative hardware shape (see Cases) must render all three config
// files without error - a real regression test for a template change that
// only happens to compile-check against one narrow hand-picked data shape
// (see server/backend/templates/device/*/default.go.tmpl's own history of
// syntax bugs found only by actually executing them).
func TestRenderAllCasesSucceeds(t *testing.T) {
	for _, c := range Cases {
		t.Run(c.Name, func(t *testing.T) {
			if _, err := RenderNetwork(c.Model, c.NetworkSettings, testMAC); err != nil {
				t.Errorf("network: %v", err)
			}
			if _, err := RenderSystem(7, c.Name, c.Model, c.SystemSettings); err != nil {
				t.Errorf("system: %v", err)
			}
			if _, err := RenderWireless(c.Model, c.WirelessSettings); err != nil {
				t.Errorf("wireless: %v", err)
			}
			if _, err := RenderSSH(c.SSHSettings); err != nil {
				t.Errorf("dropbear: %v", err)
			}
		})
	}
}

func TestRenderNetworkSwitchModelEmitsSwitchSections(t *testing.T) {
	model := mustLookupModel("OWRT-Controller Test AP (swconfig)")
	out, err := RenderNetwork(model, sharedNetworkSettings, testMAC)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "config switch\n") {
		t.Errorf("expected a config switch section, got:\n%s", out)
	}
	if !strings.Contains(out, "vlan_switch_untagged") {
		t.Errorf("expected the native/untagged switch_vlan section, got:\n%s", out)
	}
	if !strings.Contains(out, "vlan_switch_a1b2c3") {
		t.Errorf("expected a switch_vlan section for the 'guest' VLAN, got:\n%s", out)
	}
}

func TestRenderNetworkDSAModelHasNoSwitchSections(t *testing.T) {
	model := mustLookupModel("OWRT-Controller Test AP (DSA, 1 NIC)")
	out, err := RenderNetwork(model, sharedNetworkSettings, testMAC)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Contains(out, "config switch") {
		t.Errorf("expected no switch section for a DSA-style model, got:\n%s", out)
	}
}

func TestRenderNetworkMultiNICModelListsEveryNIC(t *testing.T) {
	model := mustLookupModel("OWRT-Controller Test AP (DSA, 2 NIC)")
	out, err := RenderNetwork(model, sharedNetworkSettings, testMAC)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, nic := range model.NICs {
		if !strings.Contains(out, "list ports '"+nic+"'") {
			t.Errorf("expected a bare 'list ports %s', got:\n%s", nic, out)
		}
	}
}

func TestRenderWirelessAppliesWifiDefaultsWhenAllPointersNil(t *testing.T) {
	model := mustLookupModel("OWRT-Controller Test AP (DSA, 1 NIC)")
	settings := types.EffectiveDeviceWirelessSettings{
		CountryCode: "DE",
		WIFIs: []types.DeviceWirelessWIFISettings{
			{UID: "x", SSID: "test", NetworkUntagged: boolPtr(true)}, // every other pointer field left nil
		},
	}

	out, err := RenderWireless(model, settings)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Isolate/Encryption/MACFilterType all fall back per
	// types.DeviceWirelessWIFISettings' doc comment - a non-nil *bool
	// pointing at false would still be "truthy" to a naive {{if}} on the
	// raw pointer, which is exactly the bug flattenWifi exists to avoid.
	if !strings.Contains(out, "option isolate '1'") {
		t.Errorf("expected Isolate to fall back to true, got:\n%s", out)
	}
	if !strings.Contains(out, "option encryption 'sae-mixed'") {
		t.Errorf("expected Encryption to fall back to 'sae-mixed', got:\n%s", out)
	}
	// MACFilterType falls back to "disable", which the template renders by
	// omitting the macfilter option entirely (disable is OpenWrt's default).
	if strings.Contains(out, "option macfilter") {
		t.Errorf("expected no macfilter option when MACFilterType defaults to disable, got:\n%s", out)
	}
}

func TestRenderWirelessRespectsExplicitFalseOverPointerDefault(t *testing.T) {
	model := mustLookupModel("OWRT-Controller Test AP (DSA, 1 NIC)")
	settings := types.EffectiveDeviceWirelessSettings{
		CountryCode: "DE",
		WIFIs: []types.DeviceWirelessWIFISettings{
			{UID: "x", SSID: "test", NetworkUntagged: boolPtr(true), Isolate: boolPtr(false)},
		},
	}

	out, err := RenderWireless(model, settings)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "option isolate '0'") {
		t.Errorf("expected an explicit Isolate=false to render as '0', not fall back to true, got:\n%s", out)
	}
}

func TestRenderSystemIncludesDeviceIdentity(t *testing.T) {
	out, err := RenderSystem(42, "router-1", mustLookupModel("OWRT-Controller Test AP (DSA, 1 NIC)"), sharedSystemSettings)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "option hostname 'ap-router-1'") {
		t.Errorf("expected kind + sanitized name as hostname, got:\n%s", out)
	}
	if !strings.Contains(out, "option description 'Agent #42: router-1'") {
		t.Errorf("expected the device ID and name in the description, got:\n%s", out)
	}
}

// A model's CompatVersion (set only on the few models whose images declare a
// compat_version) must land in /etc/config/system as `option compat_version`,
// otherwise `sysupgrade` refuses to flash those devices. Models without one
// must not emit the option at all (OpenWrt treats a missing option as its
// default, so an empty line would be noise).
func TestRenderSystemCompatVersion(t *testing.T) {
	withCompat, err := RenderSystem(1, "wap-ac", openwrt_models.OpenWRTModel{AP: true, CompatVersion: "1.1"}, sharedSystemSettings)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(withCompat, "option compat_version '1.1'") {
		t.Errorf("expected the model's compat_version, got:\n%s", withCompat)
	}

	withoutCompat, err := RenderSystem(2, "ap", openwrt_models.OpenWRTModel{AP: true}, sharedSystemSettings)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Contains(withoutCompat, "compat_version") {
		t.Errorf("expected no compat_version for a model without one, got:\n%s", withoutCompat)
	}
}

func TestMustLookupModelPanicsOnUnknownModel(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatalf("expected a panic for an unknown model")
		}
	}()
	mustLookupModel("Some Unsupported Router")
}

// section returns the "config interface '<name>'" block of a rendered
// network file.
func section(t *testing.T, out, name string) string {
	t.Helper()
	marker := "config interface '" + name + "'"
	i := strings.Index(out, marker)
	if i < 0 {
		t.Fatalf("no %s section in:\n%s", marker, out)
	}
	rest := out[i+len(marker):]
	if j := strings.Index(rest, "\nconfig "); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

func renderNet(t *testing.T, s types.EffectiveDeviceNetworkSettings) string {
	t.Helper()
	out, err := RenderNetwork(mustLookupModel("OWRT-Controller Test AP (DSA, 1 NIC)"), s, testMAC)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	return out
}

func TestRenderNetworkUntaggedDHCPAndVLANsAreDumbBridgesByDefault(t *testing.T) {
	out := renderNet(t, sharedNetworkSettings)
	if u := section(t, out, "untagged"); !strings.Contains(u, "option proto 'dhcp'") {
		t.Errorf("expected untagged DHCP, got %s", u)
	}
	if v := section(t, out, "vlan_a1b2c3"); !strings.Contains(v, "option proto 'none'") {
		t.Errorf("expected VLAN 10 to be a dumb bridge, got %s", v)
	}
}

func TestRenderNetworkDSABridgeVLansCarryLocalAndUntaggedIsNativePVID(t *testing.T) {
	out := renderNet(t, types.EffectiveDeviceNetworkSettings{
		UntaggedDHCP: false, // untagged is a dumb bridge too - it still needs switch.1
		VLANs: []types.DeviceVLANSettings{
			{UID: "a1", VID: 11},               // proto none
			{UID: "b2", VID: 92, IPDHCP: true}, // DHCP
		},
	})
	// Every bridge-vlan (untagged + each VLAN) must create its local
	// switch.<vid> interface - otherwise the config interface '...' section
	// that references it has no device to attach to.
	if got := strings.Count(out, "option local '1'"); got != 3 {
		t.Errorf("expected 3 bridge-vlan sections with local '1' (untagged + 2 VLANs), got %d:\n%s", got, out)
	}
	// The untagged network is the bridge's native VLAN: local_pvid marks it as
	// the PVID so a Wi-Fi member hotplugged into the bridge joins it untagged.
	// Only the untagged VLAN carries it - tagged VLANs must not.
	if got := strings.Count(out, "option local_pvid '1'"); got != 1 {
		t.Errorf("expected exactly one local_pvid (the untagged native VLAN), got %d:\n%s", got, out)
	}
	if u := section(t, out, "untagged"); !strings.Contains(u, "option device 'switch.1'") {
		t.Errorf("expected untagged to use its switch.1 sub-interface, got %s", u)
	}
}

func TestRenderNetworkPinsStableMACs(t *testing.T) {
	out := renderNet(t, types.EffectiveDeviceNetworkSettings{
		UntaggedDHCP: true,
		VLANs: []types.DeviceVLANSettings{
			{UID: "a1", VID: 11, IPDHCP: true},
			{UID: "b2", VID: 92}, // proto none: no address, so no macaddr
		},
	})
	// the management interface keeps the real base MAC (matches an existing
	// DHCP reservation)
	if u := section(t, out, "untagged"); !strings.Contains(u, "option macaddr '2c:c8:1b:ac:3f:c2'") {
		t.Errorf("expected untagged to keep the base MAC, got %s", u)
	}
	// an IP'd VLAN uses the same base MAC - a MAC is only scoped to one L2
	// domain, so it's valid on every VLAN.
	if v := section(t, out, "vlan_a1"); !strings.Contains(v, "option macaddr '2c:c8:1b:ac:3f:c2'") {
		t.Errorf("expected vlan_a1 to use the base MAC, got %s", v)
	}
	// a proto-none VLAN has no address, so no macaddr
	if v := section(t, out, "vlan_b2"); strings.Contains(v, "option macaddr") {
		t.Errorf("expected no macaddr on a proto-none VLAN, got %s", v)
	}
}

func TestRenderNetworkMACOverride(t *testing.T) {
	out := renderNet(t, types.EffectiveDeviceNetworkSettings{
		UntaggedDHCP: true,
		VLANs: []types.DeviceVLANSettings{
			{UID: "a1", VID: 11, IPDHCP: true},
			{UID: "b2", VID: 92, IPDHCP: true},
		},
		NetworkMACs: []types.DeviceNetworkMAC{
			{VLANUID: types.UntaggedVLANUID, MAC: "02:00:00:00:00:01"},
			{VLANUID: "a1", MAC: "02:00:00:00:00:02"},
		},
	})
	// a network with an override pins that override instead of the base MAC
	if u := section(t, out, "untagged"); !strings.Contains(u, "option macaddr '02:00:00:00:00:01'") {
		t.Errorf("expected untagged to use its override MAC, got %s", u)
	}
	if v := section(t, out, "vlan_a1"); !strings.Contains(v, "option macaddr '02:00:00:00:00:02'") {
		t.Errorf("expected vlan_a1 to use its override MAC, got %s", v)
	}
	// a network without an override falls back to the base MAC
	if v := section(t, out, "vlan_b2"); !strings.Contains(v, "option macaddr '2c:c8:1b:ac:3f:c2'") {
		t.Errorf("expected vlan_b2 to fall back to the base MAC, got %s", v)
	}
}

func TestRenderNetworkMACOverrideOnProtoNoneVLANIsIgnored(t *testing.T) {
	out := renderNet(t, types.EffectiveDeviceNetworkSettings{
		UntaggedDHCP: true,
		VLANs: []types.DeviceVLANSettings{
			{UID: "a1", VID: 11}, // proto none: no address
		},
		NetworkMACs: []types.DeviceNetworkMAC{
			{VLANUID: "a1", MAC: "02:00:00:00:00:02"},
		},
	})
	// an override on an addressless network must not render a macaddr
	if v := section(t, out, "vlan_a1"); strings.Contains(v, "option macaddr") {
		t.Errorf("expected no macaddr on a proto-none VLAN, got %s", v)
	}
}

func TestRenderNetworkVLANDHCP(t *testing.T) {
	s := types.EffectiveDeviceNetworkSettings{
		UntaggedDHCP: false,
		VLANs:        []types.DeviceVLANSettings{{UID: "a1", VID: 10, IPDHCP: true}},
	}
	out := renderNet(t, s)
	if v := section(t, out, "vlan_a1"); !strings.Contains(v, "option proto 'dhcp'") || strings.Contains(v, "defaultroute '0'") {
		t.Errorf("expected a DHCP VLAN that keeps its default route, got %s", v)
	}
	if u := section(t, out, "untagged"); !strings.Contains(u, "option proto 'none'") {
		t.Errorf("expected untagged to be a dumb bridge, got %s", u)
	}
}

func TestRenderNetworkStaticIPOnVLAN(t *testing.T) {
	out := renderNet(t, staticMgmtNetworkSettings)
	v := section(t, out, "vlan_a1b2c3")
	for _, want := range []string{"option proto 'static'", "option ipaddr '10.0.10.5/24'", "option gateway '10.0.10.1'", "list dns '10.0.10.1'", "list dns '1.1.1.1'"} {
		if !strings.Contains(v, want) {
			t.Errorf("expected %q in %s", want, v)
		}
	}
	if v20 := section(t, out, "vlan_d4e5f6"); !strings.Contains(v20, "option proto 'none'") {
		t.Errorf("expected VLAN 20 to stay a dumb bridge, got %s", v20)
	}
}

func TestRenderNetworkStaticIPOnUntagged(t *testing.T) {
	s := types.EffectiveDeviceNetworkSettings{
		UntaggedDHCP: false,
		StaticIPs:    []types.DeviceStaticIP{{VLANUID: types.UntaggedVLANUID, Address: "192.168.1.5/24", Gateway: "192.168.1.1"}},
	}
	u := section(t, renderNet(t, s), "untagged")
	if !strings.Contains(u, "option proto 'static'") || !strings.Contains(u, "option ipaddr '192.168.1.5/24'") {
		t.Errorf("expected a static untagged interface, got %s", u)
	}
}

func TestRenderNetworkStaticIPOverridesGroupDHCP(t *testing.T) {
	s := types.EffectiveDeviceNetworkSettings{
		UntaggedDHCP: true,
		VLANs: []types.DeviceVLANSettings{
			{UID: "a1", VID: 10, IPDHCP: true},
			{UID: "b2", VID: 20, IPDHCP: true},
		},
		StaticIPs: []types.DeviceStaticIP{
			{VLANUID: types.UntaggedVLANUID, Address: "192.168.1.5/24", Gateway: "192.168.1.1"},
			{VLANUID: "a1", Address: "10.0.10.5/24"},
		},
	}
	out := renderNet(t, s)
	if u := section(t, out, "untagged"); !strings.Contains(u, "option proto 'static'") || !strings.Contains(u, "192.168.1.5/24") || strings.Contains(u, "dhcp") {
		t.Errorf("expected the static IP to win over untagged DHCP, got %s", u)
	}
	if v := section(t, out, "vlan_a1"); !strings.Contains(v, "option proto 'static'") || strings.Contains(v, "dhcp") {
		t.Errorf("expected the static IP to win over VLAN 10's DHCP, got %s", v)
	}
	if v := section(t, out, "vlan_b2"); !strings.Contains(v, "option proto 'dhcp'") {
		t.Errorf("expected VLAN 20 without a static IP to keep DHCP, got %s", v)
	}
}

func TestRenderNetworkStaticIPForUnknownVLANIsIgnored(t *testing.T) {
	s := types.EffectiveDeviceNetworkSettings{
		UntaggedDHCP: true,
		StaticIPs:    []types.DeviceStaticIP{{VLANUID: "ff99", Address: "10.0.99.5/24"}},
	}
	if out := renderNet(t, s); strings.Contains(out, "10.0.99.5") {
		t.Errorf("a static IP for a VLAN that doesn't exist must not render, got:\n%s", out)
	}
}

// The point of referencing VLANs by uid: changing a VLAN's ID keeps its
// static IP, and the interface keeps its name (only the VLAN device and
// bridge follow the VID).
func TestRenderNetworkStaticIPSurvivesVIDChange(t *testing.T) {
	static := []types.DeviceStaticIP{{VLANUID: "a1", Address: "10.0.10.5/24"}}
	before := renderNet(t, types.EffectiveDeviceNetworkSettings{
		VLANs:     []types.DeviceVLANSettings{{UID: "a1", VID: 10}},
		StaticIPs: static,
	})
	after := renderNet(t, types.EffectiveDeviceNetworkSettings{
		VLANs:     []types.DeviceVLANSettings{{UID: "a1", VID: 30}},
		StaticIPs: static,
	})
	for name, out := range map[string]string{"before": before, "after": after} {
		v := section(t, out, "vlan_a1")
		if !strings.Contains(v, "option proto 'static'") || !strings.Contains(v, "10.0.10.5/24") {
			t.Errorf("%s the VID change: static IP lost, got %s", name, v)
		}
	}
	if !strings.Contains(before, "switch.10") || !strings.Contains(after, "switch.30") || strings.Contains(after, "switch.10") {
		t.Errorf("expected the DSA bridge-vlan interface to follow the VID (switch.10 -> switch.30)")
	}
}

func TestRenderWirelessReferencesVLANByUID(t *testing.T) {
	model := mustLookupModel("OWRT-Controller Test AP (DSA, 1 NIC)")
	out, err := RenderWireless(model, types.EffectiveDeviceWirelessSettings{
		WIFIs: []types.DeviceWirelessWIFISettings{{UID: "w1", SSID: "guest", NetworkVLANUID: strPtr("a1")}},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "option network 'vlan_a1'") {
		t.Errorf("expected the wifi on interface vlan_a1, got:\n%s", out)
	}
}

func TestRenderEscapesUserTextInUCIValues(t *testing.T) {
	evil := "x'\n\toption ttylogin '0"
	sys := types.EffectiveDeviceSystemSettings{Timezone: "UTC", TimezoneName: "UTC", Timeservers: []string{"a.example"}}
	out, err := RenderSystem(1, evil, mustLookupModel("OWRT-Controller Test AP (DSA, 1 NIC)"), sys)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "\n\toption ttylogin '0") || strings.Contains(out, "\noption ttylogin '0") {
		t.Errorf("a device name must not be able to add UCI options:\n%s", out)
	}
	if !strings.Contains(out, `option description 'Agent #1: x'\''  option ttylogin '\''0'`) {
		t.Errorf("expected the quote escaped and the line break flattened:\n%s", out)
	}
}

func TestSanitizeHostname(t *testing.T) {
	cases := map[string]string{
		"router-1":                 "router-1",
		"My Office AP":             "My-Office-AP",
		"  padded  name  ":         "padded-name",
		"x'\n\toption ttylogin '0": "x-option-ttylogin-0",
		"!!!":                      "",
		"   ":                      "",
		"":                         "",
		"CAPS 123":                 "CAPS-123",
		"a.b_c@d#e":                "a-b-c-d-e",
	}
	for in, want := range cases {
		if got := sanitizeHostname(in); got != want {
			t.Errorf("sanitizeHostname(%q) = %q, want %q", in, got, want)
		}
	}
	if got := sanitizeHostname(strings.Repeat("a", 60)); len(got) != 50 || strings.HasSuffix(got, "-") {
		t.Errorf("expected truncation to 50 chars without a trailing hyphen, got %q (%d chars)", got, len(got))
	}
}

func usteerSettings(enabled bool, wifis ...types.DeviceWirelessWIFISettings) types.EffectiveDeviceWirelessSettings {
	return types.EffectiveDeviceWirelessSettings{
		CountryCode: "DE",
		EffectiveUsteerSettings: types.EffectiveUsteerSettings{
			UsteerEnabled: enabled, UsteerLoadBalancingThreshold: 10, UsteerBandSteeringThreshold: 15,
			UsteerRoamScanSNR: -65, UsteerRoamTriggerSNR: -75, UsteerSignalDiffThreshold: 8,
		},
		WIFIs: wifis,
	}
}

func TestRenderUsteerListsOnlyTheParticipatingNetworks(t *testing.T) {
	model := mustLookupModel("OWRT-Controller Test AP (DSA, 1 NIC)")
	s := usteerSettings(true,
		types.DeviceWirelessWIFISettings{UID: "a", SSID: "office"},                        // flag unset = takes part
		types.DeviceWirelessWIFISettings{UID: "b", SSID: "guest", Usteer: boolPtr(false)}, // excluded
		types.DeviceWirelessWIFISettings{UID: "c", SSID: "Bob's", Usteer: boolPtr(true)})
	out, err := RenderUsteer(model, s, "vlan_a1b2c3")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"config usteer", "option network 'vlan_a1b2c3'", "option local_mode '0'",
		"option load_balancing_threshold '10'", "option band_steering_threshold '15'",
		"option roam_scan_snr '-65'", "option roam_trigger_snr '-75'", "option signal_diff_threshold '8'",
		"list ssid_list 'office'", `list ssid_list 'Bob'\''s'`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "guest") {
		t.Errorf("an excluded network must not be listed:\n%s", out)
	}
}

func TestRenderUsteerIsAStubUnlessActive(t *testing.T) {
	model := mustLookupModel("OWRT-Controller Test AP (DSA, 1 NIC)")
	net := types.DeviceWirelessWIFISettings{UID: "a", SSID: "office"}
	off, _ := RenderUsteer(model, usteerSettings(false, net), "untagged")
	noNetworks, _ := RenderUsteer(model, usteerSettings(true, types.DeviceWirelessWIFISettings{UID: "a", SSID: "x", Usteer: boolPtr(false)}), "untagged")
	on, _ := RenderUsteer(model, usteerSettings(true, net), "untagged")
	for name, out := range map[string]string{"disabled": off, "enabled but no network takes part": noNetworks} {
		if strings.Contains(out, "config usteer") || strings.Contains(out, "ssid_list") {
			t.Errorf("%s: expected only the stub, got:\n%s", name, out)
		}
	}
	if off == on || noNetworks == on {
		t.Errorf("the stub must differ from the active file, or switching it off would never be applied")
	}
	if UsteerActive(usteerSettings(true, net)) != true || UsteerActive(usteerSettings(false, net)) != false {
		t.Errorf("UsteerActive: enabled with a network is active, disabled is not")
	}
}

func TestRenderSSH(t *testing.T) {
	out, err := RenderSSH(types.EffectiveDeviceSSHSettings{Enabled: true, Port: 2222, PasswordAuth: false, RootPasswordAuth: true})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, want := range []string{"config dropbear", "option enable '1'", "option Port '2222'", "option PasswordAuth 'off'", "option RootPasswordAuth 'on'"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected %q in:\n%s", want, out)
		}
	}
	out, err = RenderSSH(types.EffectiveDeviceSSHSettings{Port: 22})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(out, "option enable '0'") {
		t.Errorf("expected a disabled SSH server, got:\n%s", out)
	}
}

func TestRenderAuthorizedKeys(t *testing.T) {
	got := RenderAuthorizedKeys([]string{"ssh-ed25519 AAAA a", " ", "ssh-rsa BBBB b\nssh-ed25519 CCCC injected"})
	want := "ssh-ed25519 AAAA a\nssh-rsa BBBB b ssh-ed25519 CCCC injected\n"
	if got != want {
		t.Errorf("expected one key per line, blanks dropped, no line break inside a key: got %q, want %q", got, want)
	}
	if RenderAuthorizedKeys([]string{}) != "" {
		t.Errorf("an empty key list must render an empty file")
	}
}
