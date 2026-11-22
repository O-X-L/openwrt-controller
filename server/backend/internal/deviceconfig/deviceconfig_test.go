package deviceconfig

import (
	"controller/internal/config/openwrt_models"
	"errors"
	"strings"
	"testing"
	"time"

	"controller/internal/db"
	"controller/internal/types"
)

const testModel = "OWRT-Controller Test AP (DSA, 1 NIC)"

func TestHashIsStableAndSensitive(t *testing.T) {
	a := map[string]string{"/a": "1", "/b": "2"}
	b := map[string]string{"/b": "2", "/a": "1"}
	if Hash(a) != Hash(b) {
		t.Errorf("hash must not depend on map order")
	}
	if Hash(a) == Hash(map[string]string{"/a": "1", "/b": "3"}) {
		t.Errorf("hash must change with the content")
	}
	if Hash(map[string]string{"/a": "12"}) == Hash(map[string]string{"/a1": "2"}) {
		t.Errorf("path and content must not run together")
	}
}

type fixture struct {
	store      *db.DataStore
	vlans      []types.DeviceVLANSettings
	networkHit int
}

func newFixture() *fixture {
	f := &fixture{vlans: []types.DeviceVLANSettings{{UID: "a1", VID: 10}}}
	f.store = &db.DataStore{
		NetworkSettings: &db.TestMockDeviceNetworkSettingsStore{
			ResolveEffectiveNetworkSettingsFunc: func(int) (types.EffectiveDeviceNetworkSettings, error) {
				f.networkHit++
				return types.EffectiveDeviceNetworkSettings{UntaggedDHCP: true, VLANs: f.vlans}, nil
			},
		},
		StaticIPs:        &db.TestMockDeviceStaticIPStore{},
		NetworkMACs:      &db.TestMockDeviceNetworkMACStore{},
		SystemSettings:   &db.TestMockDeviceSystemSettingsStore{},
		SSHSettings:      &db.TestMockDeviceSSHSettingsStore{},
		WirelessSettings: &db.TestMockDeviceWirelessSettingsStore{},
	}
	return f
}

func device(id int, applied *time.Time, hash string) types.Device {
	m := testModel
	return types.Device{ID: id, Name: "ap", GroupID: 2, Model: &m, LastConfigUpdateAt: applied, LastConfigHash: hash}
}

func TestStatusUnmanagedNeverAppliedAndUnknown(t *testing.T) {
	r := NewRenderer(newFixture().store)
	now := time.Now()

	if got := r.Status(types.Device{ID: 1}); got != StatusUnmanaged {
		t.Errorf("no model: got %q", got)
	}
	if got := r.Status(device(1, nil, "")); got != StatusUnknown {
		t.Errorf("unknown: got %q", got)
	}
	if got := r.Status(device(1, &now, "")); got != StatusUnknown {
		t.Errorf("applied before hashes were recorded: got %q", got)
	}
	unsupported := "no such model"
	d := device(1, &now, "x")
	d.Model = &unsupported
	if got := r.Status(d); got != StatusUnknown {
		t.Errorf("unsupported model: got %q", got)
	}
}

func TestStatusUpToDateThenOutdatedWhenSettingsChange(t *testing.T) {
	f := newFixture()
	now := time.Now()
	d := device(1, &now, "")

	model, _ := modelFor(t)
	files, err := NewRenderer(f.store).Files(d, model)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	d.LastConfigHash = Hash(files)

	if got := NewRenderer(f.store).Status(d); got != StatusUpToDate {
		t.Fatalf("expected up to date, got %q", got)
	}

	f.vlans = append(f.vlans, types.DeviceVLANSettings{UID: "b2", VID: 20})
	if got := NewRenderer(f.store).Status(d); got != StatusOutdated {
		t.Errorf("a changed effective config must be outdated, got %q", got)
	}
}

func TestStatusOutdatedWhenDeviceStaticIPChanges(t *testing.T) {
	f := newFixture()
	now := time.Now()
	d := device(1, &now, "")
	model, _ := modelFor(t)
	files, _ := NewRenderer(f.store).Files(d, model)
	d.LastConfigHash = Hash(files)

	f.store.StaticIPs = &db.TestMockDeviceStaticIPStore{
		ListStaticIPsFunc: func(int) ([]types.DeviceStaticIP, error) {
			return []types.DeviceStaticIP{{VLANUID: types.UntaggedVLANUID, Address: "192.168.1.5/24"}}, nil
		},
	}
	if got := NewRenderer(f.store).Status(d); got != StatusOutdated {
		t.Errorf("a new device static IP must be outdated, got %q", got)
	}
}

func TestStatusOutdatedWhenDeviceMACOverrideChanges(t *testing.T) {
	f := newFixture()
	now := time.Now()
	d := device(1, &now, "")
	model, _ := modelFor(t)
	files, _ := NewRenderer(f.store).Files(d, model)
	d.LastConfigHash = Hash(files)

	f.store.NetworkMACs = &db.TestMockDeviceNetworkMACStore{
		ListNetworkMACsFunc: func(int) ([]types.DeviceNetworkMAC, error) {
			return []types.DeviceNetworkMAC{{VLANUID: types.UntaggedVLANUID, MAC: "02:00:00:00:00:01"}}, nil
		},
	}
	if got := NewRenderer(f.store).Status(d); got != StatusOutdated {
		t.Errorf("a new device MAC override must be outdated, got %q", got)
	}
}

func TestFilesRenderMACOverride(t *testing.T) {
	f := newFixture()
	f.vlans = []types.DeviceVLANSettings{{UID: "a1", VID: 10, IPDHCP: true}}
	f.store.NetworkMACs = &db.TestMockDeviceNetworkMACStore{
		ListNetworkMACsFunc: func(int) ([]types.DeviceNetworkMAC, error) {
			return []types.DeviceNetworkMAC{{VLANUID: "a1", MAC: "02:00:00:00:00:02"}}, nil
		},
	}
	d := device(1, nil, "")
	d.MACAddress = "2c:c8:1b:ac:3f:c2"
	model, _ := modelFor(t)
	files, err := NewRenderer(f.store).Files(d, model)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	// the untagged management interface keeps the base MAC, the overridden
	// VLAN pins its override
	if !strings.Contains(files[PathNetwork], "option macaddr '2c:c8:1b:ac:3f:c2'") {
		t.Errorf("expected the base MAC on the untagged interface:\n%s", files[PathNetwork])
	}
	if !strings.Contains(files[PathNetwork], "option macaddr '02:00:00:00:00:02'") {
		t.Errorf("expected the override MAC on the VLAN interface:\n%s", files[PathNetwork])
	}
}

func TestStatusUnknownWhenRenderingFails(t *testing.T) {
	f := newFixture()
	f.store.SystemSettings = &db.TestMockDeviceSystemSettingsStore{
		ResolveEffectiveSystemSettingsFunc: func(int) (types.EffectiveDeviceSystemSettings, error) {
			return types.EffectiveDeviceSystemSettings{}, errors.New("boom")
		},
	}
	now := time.Now()
	if got := NewRenderer(f.store).Status(device(1, &now, "x")); got != StatusUnknown {
		t.Errorf("got %q", got)
	}
}

func TestRendererResolvesEachGroupOnce(t *testing.T) {
	f := newFixture()
	r := NewRenderer(f.store)
	model, _ := modelFor(t)
	for id := 1; id <= 5; id++ {
		if _, err := r.Files(device(id, nil, ""), model); err != nil {
			t.Fatalf("render: %v", err)
		}
	}
	if f.networkHit != 1 {
		t.Errorf("expected the group's settings to be resolved once for 5 devices, got %d", f.networkHit)
	}
}

func modelFor(t *testing.T) (m openwrt_models.OpenWRTModel, ok bool) {
	t.Helper()
	m, ok = openwrt_models.Lookup(testModel)
	if !ok {
		t.Fatalf("test model %q missing", testModel)
	}
	return m, ok
}

func TestFilesFailForWifiReferencingMissingVLAN(t *testing.T) {
	f := newFixture() // network settings have one VLAN, uid "a1"
	missing := "ff"
	f.store.WirelessSettings = &db.TestMockDeviceWirelessSettingsStore{
		ResolveEffectiveWirelessSettingsFunc: func(int) (types.EffectiveDeviceWirelessSettings, error) {
			return types.EffectiveDeviceWirelessSettings{CountryCode: "DE", WIFIs: []types.DeviceWirelessWIFISettings{
				{UID: "w1", SSID: "guest", NetworkVLANUID: &missing},
			}}, nil
		},
	}
	model, _ := modelFor(t)
	if _, err := NewRenderer(f.store).Files(device(1, nil, ""), model); err == nil {
		t.Fatalf("expected an error for a wifi on a VLAN that does not exist")
	}

	now := time.Now()
	if got := NewRenderer(f.store).Status(device(1, &now, "x")); got != StatusUnknown {
		t.Errorf("a device that can't be rendered must be unknown, got %q", got)
	}
}

func TestFilesAcceptWifiOnExistingVLANAndUntagged(t *testing.T) {
	f := newFixture()
	existing, yes := "a1", true
	f.store.WirelessSettings = &db.TestMockDeviceWirelessSettingsStore{
		ResolveEffectiveWirelessSettingsFunc: func(int) (types.EffectiveDeviceWirelessSettings, error) {
			return types.EffectiveDeviceWirelessSettings{CountryCode: "DE", WIFIs: []types.DeviceWirelessWIFISettings{
				{UID: "w1", SSID: "guest", NetworkVLANUID: &existing},
				{UID: "w2", SSID: "main", NetworkUntagged: &yes},
			}}, nil
		},
	}
	model, _ := modelFor(t)
	if _, err := NewRenderer(f.store).Files(device(1, nil, ""), model); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestFilesFailForWifiWithoutCountryCode(t *testing.T) {
	f := newFixture()
	yes := true
	f.store.WirelessSettings = &db.TestMockDeviceWirelessSettingsStore{
		ResolveEffectiveWirelessSettingsFunc: func(int) (types.EffectiveDeviceWirelessSettings, error) {
			return types.EffectiveDeviceWirelessSettings{WIFIs: []types.DeviceWirelessWIFISettings{
				{UID: "w1", SSID: "main", NetworkUntagged: &yes},
			}}, nil
		},
	}
	model, _ := modelFor(t)
	if _, err := NewRenderer(f.store).Files(device(1, nil, ""), model); err == nil {
		t.Fatalf("expected an error: an SSID without a country code")
	}
}

func TestFilesFailForSyslogForwardingWithoutServer(t *testing.T) {
	f := newFixture()
	f.store.SystemSettings = &db.TestMockDeviceSystemSettingsStore{
		ResolveEffectiveSystemSettingsFunc: func(int) (types.EffectiveDeviceSystemSettings, error) {
			return types.EffectiveDeviceSystemSettings{SyslogForwarding: true}, nil
		},
	}
	model, _ := modelFor(t)
	if _, err := NewRenderer(f.store).Files(device(1, nil, ""), model); err == nil {
		t.Fatalf("expected an error: syslog forwarding without a server")
	}
}

func ssidFixture(wl types.EffectiveDeviceWirelessSettings) *fixture {
	f := newFixture() // one VLAN: uid "a1", VID 10
	f.store.WirelessSettings = &db.TestMockDeviceWirelessSettingsStore{
		ResolveEffectiveWirelessSettingsFunc: func(int) (types.EffectiveDeviceWirelessSettings, error) { return wl, nil },
	}
	return f
}

func TestSSIDsListWhatTheDeviceBroadcastsWithBandsAndVLAN(t *testing.T) {
	yes, no := true, false
	vlan := "a1"
	f := ssidFixture(types.EffectiveDeviceWirelessSettings{WIFIs: []types.DeviceWirelessWIFISettings{
		{UID: "w1", SSID: "office", NetworkUntagged: &yes},
		{UID: "w2", SSID: "guest", NetworkVLANUID: &vlan, Hidden: &yes, Wifi5G: &no},
		{UID: "w3", SSID: "6ghz-only", NetworkUntagged: &yes, Wifi2G: &no, Wifi5G: &no}, // the model has no 6 GHz radio
	}})
	got := NewRenderer(f.store).SSIDs(device(1, nil, ""))
	if len(got) != 2 {
		t.Fatalf("expected 2 networks (the 6 GHz one runs nowhere), got %+v", got)
	}
	if got[0].SSID != "office" || got[0].VLANID != 0 || len(got[0].Bands) != 2 || got[0].Bands[0] != "2g" || got[0].Bands[1] != "5g" {
		t.Errorf("unexpected untagged network: %+v", got[0])
	}
	if got[1].SSID != "guest" || got[1].VLANID != 10 || !got[1].Hidden || len(got[1].Bands) != 1 || got[1].Bands[0] != "2g" {
		t.Errorf("unexpected VLAN network: %+v", got[1])
	}
}

func TestSSIDsSkipSwitchedOffRadios(t *testing.T) {
	yes := true
	f := ssidFixture(types.EffectiveDeviceWirelessSettings{
		Wifi2GDisabled: true,
		WIFIs:          []types.DeviceWirelessWIFISettings{{UID: "w1", SSID: "office", NetworkUntagged: &yes}},
	})
	got := NewRenderer(f.store).SSIDs(device(1, nil, ""))
	if len(got) != 1 || len(got[0].Bands) != 1 || got[0].Bands[0] != "5g" {
		t.Errorf("only the 5 GHz radio is on: %+v", got)
	}
	f = ssidFixture(types.EffectiveDeviceWirelessSettings{
		Wifi2GDisabled: true, Wifi5GDisabled: true,
		WIFIs: []types.DeviceWirelessWIFISettings{{UID: "w1", SSID: "office", NetworkUntagged: &yes}},
	})
	if got := NewRenderer(f.store).SSIDs(device(1, nil, "")); len(got) != 0 {
		t.Errorf("every radio is off, nothing is broadcast: %+v", got)
	}
}

func TestSSIDsEmptyWithoutAManagedDevice(t *testing.T) {
	r := NewRenderer(ssidFixture(types.EffectiveDeviceWirelessSettings{}).store)
	if got := r.SSIDs(types.Device{ID: 1}); got != nil {
		t.Errorf("an unmanaged device broadcasts nothing we know of: %+v", got)
	}
	unsupported := "no such model"
	if got := r.SSIDs(types.Device{ID: 1, Model: &unsupported}); got != nil {
		t.Errorf("an unsupported model: %+v", got)
	}
}

func TestUsteerNetworkIsTheFirstOneTheDeviceHasAnAddressIn(t *testing.T) {
	vlans := []types.DeviceVLANSettings{{UID: "a1", VID: 10}, {UID: "b2", VID: 20, IPDHCP: true}, {UID: "c3", VID: 30}}
	for name, tc := range map[string]struct {
		n    types.EffectiveDeviceNetworkSettings
		want string
	}{
		"untagged DHCP wins":                {types.EffectiveDeviceNetworkSettings{UntaggedDHCP: true, VLANs: vlans}, "untagged"},
		"untagged static IP":                {types.EffectiveDeviceNetworkSettings{VLANs: vlans, StaticIPs: []types.DeviceStaticIP{{VLANUID: types.UntaggedVLANUID}}}, "untagged"},
		"first VLAN with DHCP":              {types.EffectiveDeviceNetworkSettings{VLANs: vlans}, "vlan_b2"},
		"a static IP counts, in VLAN order": {types.EffectiveDeviceNetworkSettings{VLANs: vlans, StaticIPs: []types.DeviceStaticIP{{VLANUID: "a1"}}}, "vlan_a1"},
		"no address anywhere: untagged":     {types.EffectiveDeviceNetworkSettings{VLANs: vlans[:1]}, "untagged"},
	} {
		if got := usteerNetwork(tc.n); got != tc.want {
			t.Errorf("%s: expected %q, got %q", name, tc.want, got)
		}
	}
}

func TestFilesIncludeTheUsteerConfig(t *testing.T) {
	f := newFixture()
	model, _ := modelFor(t)
	files, err := NewRenderer(f.store).Files(device(1, nil, ""), model)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := files[PathUsteer]; !ok {
		t.Errorf("the usteer file must always be part of the update (the stub is what switches it off): %v", files)
	}
}

func TestFilesIncludeTheDropbearConfigAndAuthorizedKeysOnlyWhenManaged(t *testing.T) {
	f := newFixture()
	model, _ := modelFor(t)
	var keys []string
	f.store.SSHSettings = &db.TestMockDeviceSSHSettingsStore{
		ResolveEffectiveSSHSettingsFunc: func(int) (types.EffectiveDeviceSSHSettings, error) {
			return types.EffectiveDeviceSSHSettings{Enabled: true, Port: 2222, PasswordAuth: true, RootPasswordAuth: true, AuthorizedKeys: keys}, nil
		},
	}

	files, err := NewRenderer(f.store).Files(device(1, nil, ""), model)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(files[PathSSH], "option Port '2222'") {
		t.Errorf("the dropbear config must be rendered from the SSH settings: %q", files[PathSSH])
	}
	if _, ok := files[PathAuthorizedKeys]; ok {
		t.Errorf("authorized_keys must be left alone while no group manages it: %v", files)
	}

	keys = []string{"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIA admin@example"}
	files, err = NewRenderer(f.store).Files(device(1, nil, ""), model)
	if err != nil {
		t.Fatal(err)
	}
	if files[PathAuthorizedKeys] != keys[0]+"\n" {
		t.Errorf("expected the managed key list as authorized_keys, got %q", files[PathAuthorizedKeys])
	}

	keys = []string{}
	files, err = NewRenderer(f.store).Files(device(1, nil, ""), model)
	if err != nil {
		t.Fatal(err)
	}
	if content, ok := files[PathAuthorizedKeys]; !ok || content != "" {
		t.Errorf("an explicitly empty key list must render an empty authorized_keys, got %q (present: %v)", content, ok)
	}
}

func TestCheckSSHSettingsRefusesAnSSHServerNobodyCanLogInTo(t *testing.T) {
	cases := []struct {
		name string
		s    types.EffectiveDeviceSSHSettings
		ok   bool
	}{
		{"password logins on", types.EffectiveDeviceSSHSettings{Enabled: true, PasswordAuth: true, AuthorizedKeys: []string{}}, true},
		{"keys only, with a key", types.EffectiveDeviceSSHSettings{Enabled: true, AuthorizedKeys: []string{"ssh-ed25519 AAAA"}}, true},
		{"keys only, file not managed (hand-added keys may exist)", types.EffectiveDeviceSSHSettings{Enabled: true}, true},
		{"ssh switched off", types.EffectiveDeviceSSHSettings{AuthorizedKeys: []string{}}, true},
		{"keys only, managed but empty", types.EffectiveDeviceSSHSettings{Enabled: true, AuthorizedKeys: []string{}}, false},
	}
	for _, c := range cases {
		if err := checkSSHSettings(c.s); (err == nil) != c.ok {
			t.Errorf("%s: got %v", c.name, err)
		}
	}
}

func TestApplyCommandsArePerFileMtimeGuarded(t *testing.T) {
	cmds := ApplyCommands()
	if len(cmds) != 5 {
		t.Fatalf("expected 5 apply commands (system, network, wireless, dropbear, usteer), got %d", len(cmds))
	}

	// system: reload only when /etc/config/system changed recently
	if !strings.Contains(cmds[0], "find /etc/config/system -mmin -3") || !strings.Contains(cmds[0], "/etc/init.d/system reload") {
		t.Errorf("system apply must be guarded by /etc/config/system's mtime: %q", cmds[0])
	}

	// network: restart + firewall only when /etc/config/network changed recently
	for _, want := range []string{
		"find /etc/config/network -mmin -3",
		"/etc/init.d/network restart",
		"/etc/init.d/firewall stop 2>/dev/null || true",
		"/etc/init.d/firewall disable || true",
	} {
		if !strings.Contains(cmds[1], want) {
			t.Errorf("network apply must carry %q: %q", want, cmds[1])
		}
	}
	if strings.Contains(cmds[0], "firewall") {
		t.Errorf("the firewall commands must travel with the network step, not system: %q", cmds[0])
	}

	// wireless: wifi reload only when wireless changed AND network did not
	if !strings.Contains(cmds[2], "find /etc/config/wireless -mmin -3") ||
		!strings.Contains(cmds[2], `[ -z "$(find /etc/config/network -mmin -3 2>/dev/null)" ]`) ||
		!strings.Contains(cmds[2], "wifi reload") {
		t.Errorf("wireless apply must reload wifi only on a wireless-only change: %q", cmds[2])
	}

	// dropbear: restart only when /etc/config/dropbear changed recently
	if !strings.Contains(cmds[3], "find /etc/config/dropbear -mmin -3") || !strings.Contains(cmds[3], "/etc/init.d/dropbear restart") {
		t.Errorf("dropbear apply must be guarded by /etc/config/dropbear's mtime: %q", cmds[3])
	}

	// usteer: last (it may wait for the network to install its package),
	// guarded by /etc/config/usteer's mtime, still self-contained
	if !strings.Contains(cmds[4], "find /etc/config/usteer -mmin -3") || !strings.Contains(cmds[4], "config usteer") {
		t.Errorf("usteer apply must be guarded by /etc/config/usteer's mtime: %q", cmds[4])
	}

	// every step prints ok when it actually runs, so the WebUI has something
	// to show as the task's apply output
	for i, cmd := range cmds {
		if !strings.Contains(cmd, "echo ok") {
			t.Errorf("apply command %d must print 'ok' on success: %q", i, cmd)
		}
	}
}
