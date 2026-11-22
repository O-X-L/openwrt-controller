package db

import (
	"testing"

	"controller/internal/types"
)

func TestGetNetworkSettingsByGroupNotFound(t *testing.T) {
	store, groupStore := newTestNetworkSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	if _, err := store.GetNetworkSettingsByGroup(def.ID); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestUpsertNetworkSettingsCreatesRowAndVLANs(t *testing.T) {
	store, groupStore := newTestNetworkSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	ns, err := store.UpsertNetworkSettings(def.ID, []types.DeviceVLANSettings{{UID: "a", VID: 10}, {UID: "b", VID: 20}}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ns.VLANs) != 2 {
		t.Fatalf("expected 2 VLANs, got %+v", ns.VLANs)
	}

	got, err := store.GetNetworkSettingsByGroup(def.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got.VLANs) != 2 {
		t.Errorf("expected 2 persisted VLANs, got %+v", got.VLANs)
	}
}

func TestUpsertNetworkSettingsIsFullReplace(t *testing.T) {
	store, groupStore := newTestNetworkSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	if _, err := store.UpsertNetworkSettings(def.ID, []types.DeviceVLANSettings{{UID: "a", VID: 10}}, nil); err != nil {
		t.Fatalf("setup: %v", err)
	}

	ns, err := store.UpsertNetworkSettings(def.ID, []types.DeviceVLANSettings{{UID: "b", VID: 20}}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ns.VLANs) != 1 || ns.VLANs[0].VID != 20 {
		t.Errorf("expected the old VLAN to be replaced, not merged, got %+v", ns.VLANs)
	}
}

func TestUpsertNetworkSettingsNilVLANsDeletesRow(t *testing.T) {
	store, groupStore := newTestNetworkSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	if _, err := store.UpsertNetworkSettings(def.ID, []types.DeviceVLANSettings{{UID: "a", VID: 10}}, nil); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := store.UpsertNetworkSettings(def.ID, nil, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if _, err := store.GetNetworkSettingsByGroup(def.ID); err != ErrNotFound {
		t.Fatalf("expected the row to be deleted (ErrNotFound), got %v", err)
	}
}

func TestUpsertNetworkSettingsEmptySliceOverridesToNoVLANs(t *testing.T) {
	store, groupStore := newTestNetworkSettingsStore(t)
	global, def := globalAndDefault(t, groupStore)

	if _, err := store.UpsertNetworkSettings(global.ID, []types.DeviceVLANSettings{{UID: "a", VID: 10}}, nil); err != nil {
		t.Fatalf("setup: %v", err)
	}
	// default explicitly sets an empty VLAN list - must NOT inherit global's.
	if _, err := store.UpsertNetworkSettings(def.ID, []types.DeviceVLANSettings{}, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	effective, err := store.ResolveEffectiveNetworkSettings(def.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(effective.VLANs) != 0 {
		t.Errorf("expected no VLANs (explicit empty override, not inherited), got %+v", effective.VLANs)
	}
}

func TestDeletingGroupCascadesItsNetworkSettings(t *testing.T) {
	store, groupStore := newTestNetworkSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)
	leaf, err := groupStore.AddGroup(def.ID, "Leaf")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := store.UpsertNetworkSettings(leaf.ID, []types.DeviceVLANSettings{{UID: "a", VID: 10}}, nil); err != nil {
		t.Fatalf("setup: %v", err)
	}

	if err := groupStore.DeleteGroup(leaf.ID); err != nil {
		t.Fatalf("unexpected error deleting group: %v", err)
	}

	if _, err := store.GetNetworkSettingsByGroup(leaf.ID); err != ErrNotFound {
		t.Fatalf("expected the settings row (and its VLANs) to be gone via ON DELETE CASCADE, got %v", err)
	}
}

func TestResolveEffectiveNetworkSettingsWalksAncestorChain(t *testing.T) {
	store, groupStore := newTestNetworkSettingsStore(t)
	global, def := globalAndDefault(t, groupStore)
	leaf, err := groupStore.AddGroup(def.ID, "Leaf")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	if _, err := store.UpsertNetworkSettings(global.ID, []types.DeviceVLANSettings{{UID: "a", VID: 10}}, nil); err != nil {
		t.Fatalf("setup: %v", err)
	}

	effective, err := store.ResolveEffectiveNetworkSettings(leaf.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(effective.VLANs) != 1 || effective.VLANs[0].VID != 10 {
		t.Errorf("expected the VLAN inherited from global, got %+v", effective.VLANs)
	}

	if _, err := store.UpsertNetworkSettings(leaf.ID, []types.DeviceVLANSettings{{UID: "b", VID: 20}}, nil); err != nil {
		t.Fatalf("setup: %v", err)
	}
	effective, err = store.ResolveEffectiveNetworkSettings(leaf.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(effective.VLANs) != 1 || effective.VLANs[0].VID != 20 {
		t.Errorf("expected the leaf's own override to win, got %+v", effective.VLANs)
	}
}

func TestResolveEffectiveNetworkSettingsFallsBackToEmpty(t *testing.T) {
	store, groupStore := newTestNetworkSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	effective, err := store.ResolveEffectiveNetworkSettings(def.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if effective.VLANs == nil || len(effective.VLANs) != 0 {
		t.Errorf("expected an empty (non-nil) VLAN list, got %+v", effective.VLANs)
	}
}

func TestResolveEffectiveNetworkSettingsForDeviceDelegatesViaGroupID(t *testing.T) {
	store, groupStore := newTestNetworkSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)
	deviceStore := &DefaultDeviceStore{DB: groupStore.DB}

	if _, err := store.UpsertNetworkSettings(def.ID, []types.DeviceVLANSettings{{UID: "a", VID: 10}}, nil); err != nil {
		t.Fatalf("setup: %v", err)
	}
	d, err := deviceStore.AddDevice("router-1", "abc123", "hash", def.ID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	effective, err := store.ResolveEffectiveNetworkSettingsForDevice(d.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(effective.VLANs) != 1 || effective.VLANs[0].VID != 10 {
		t.Errorf("expected the device's group override, got %+v", effective.VLANs)
	}
}

func TestUpsertNetworkSettingsUntaggedOnlyKeepsVLANsInherited(t *testing.T) {
	store, groupStore := newTestNetworkSettingsStore(t)
	global, def := globalAndDefault(t, groupStore)

	if _, err := store.UpsertNetworkSettings(global.ID, []types.DeviceVLANSettings{{UID: "a", VID: 10}}, nil); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := store.UpsertNetworkSettings(def.ID, nil, boolPtr(false)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	raw, err := store.GetNetworkSettingsByGroup(def.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if raw.VLANs != nil {
		t.Errorf("expected VLANs to stay nil (inherit), got %+v", raw.VLANs)
	}
	eff, err := store.ResolveEffectiveNetworkSettings(def.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(eff.VLANs) != 1 || eff.VLANs[0].VID != 10 {
		t.Errorf("expected VLANs inherited from the parent, got %+v", eff.VLANs)
	}
	if eff.UntaggedDHCP {
		t.Errorf("expected the group's untagged_dhcp=false to win")
	}
}

func TestResolveEffectiveNetworkSettingsUntaggedDHCPDefaultsToTrue(t *testing.T) {
	store, groupStore := newTestNetworkSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)

	eff, err := store.ResolveEffectiveNetworkSettings(def.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !eff.UntaggedDHCP {
		t.Errorf("expected untagged DHCP by default")
	}
}

func TestUpsertNetworkSettingsPersistsIPDHCPAndUntaggedInherits(t *testing.T) {
	store, groupStore := newTestNetworkSettingsStore(t)
	global, def := globalAndDefault(t, groupStore)

	if _, err := store.UpsertNetworkSettings(global.ID, nil, boolPtr(false)); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := store.UpsertNetworkSettings(def.ID, []types.DeviceVLANSettings{{UID: "a", VID: 10, IPDHCP: true}}, nil); err != nil {
		t.Fatalf("setup: %v", err)
	}
	eff, err := store.ResolveEffectiveNetworkSettings(def.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(eff.VLANs) != 1 || !eff.VLANs[0].IPDHCP {
		t.Errorf("expected ip_dhcp to round-trip, got %+v", eff.VLANs)
	}
	if eff.UntaggedDHCP {
		t.Errorf("expected untagged_dhcp=false inherited from the parent")
	}
}

func TestStaticIPsReplaceListAndResolveForDevice(t *testing.T) {
	store, groupStore := newTestNetworkSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)
	deviceStore := &DefaultDeviceStore{DB: groupStore.DB}
	ipStore := &DefaultDeviceStaticIPStore{DB: groupStore.DB}
	d, err := deviceStore.AddDevice("ap-1", "abc123", "hash", def.ID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	if _, err := ipStore.ReplaceStaticIPs(d.ID, []types.DeviceStaticIP{
		{VLANUID: types.UntaggedVLANUID, Address: "192.168.1.5/24", Gateway: "192.168.1.1", DNS: []string{"1.1.1.1"}},
		{VLANUID: "a1", Address: "10.0.10.5/24"},
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	eff, err := store.ResolveEffectiveNetworkSettingsForDevice(d.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	byUID := map[string]types.DeviceStaticIP{}
	for _, ip := range eff.StaticIPs {
		byUID[ip.VLANUID] = ip
	}
	if len(byUID) != 2 || byUID[types.UntaggedVLANUID].DNS[0] != "1.1.1.1" || byUID["a1"].Address != "10.0.10.5/24" {
		t.Errorf("unexpected static IPs %+v", eff.StaticIPs)
	}

	if _, err := ipStore.ReplaceStaticIPs(d.ID, []types.DeviceStaticIP{{VLANUID: types.UntaggedVLANUID, Address: "192.168.1.9/24"}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	ips, err := ipStore.ListStaticIPs(d.ID)
	if err != nil || len(ips) != 1 || ips[0].Address != "192.168.1.9/24" {
		t.Errorf("expected a full replace, got %+v (err %v)", ips, err)
	}

	if _, err := ipStore.ReplaceStaticIPs(d.ID, []types.DeviceStaticIP{}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if ips, _ := ipStore.ListStaticIPs(d.ID); len(ips) != 0 {
		t.Errorf("expected the list to be cleared, got %+v", ips)
	}
}
