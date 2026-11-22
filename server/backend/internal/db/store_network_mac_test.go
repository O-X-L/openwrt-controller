package db

import (
	"testing"

	"controller/internal/types"
)

func TestNetworkMACsReplaceListAndResolveForDevice(t *testing.T) {
	store, groupStore := newTestNetworkSettingsStore(t)
	_, def := globalAndDefault(t, groupStore)
	deviceStore := &DefaultDeviceStore{DB: groupStore.DB}
	macStore := &DefaultDeviceNetworkMACStore{DB: groupStore.DB}
	d, err := deviceStore.AddDevice("ap-1", "abc123", "hash", def.ID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	if _, err := macStore.ReplaceNetworkMACs(d.ID, []types.DeviceNetworkMAC{
		{VLANUID: types.UntaggedVLANUID, MAC: "2c:c8:1b:ac:3f:c2"},
		{VLANUID: "a1", MAC: "02:00:00:00:00:02"},
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	eff, err := store.ResolveEffectiveNetworkSettingsForDevice(d.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	byUID := map[string]types.DeviceNetworkMAC{}
	for _, m := range eff.NetworkMACs {
		byUID[m.VLANUID] = m
	}
	if len(byUID) != 2 || byUID[types.UntaggedVLANUID].MAC != "2c:c8:1b:ac:3f:c2" || byUID["a1"].MAC != "02:00:00:00:00:02" {
		t.Errorf("unexpected network MACs %+v", eff.NetworkMACs)
	}

	if _, err := macStore.ReplaceNetworkMACs(d.ID, []types.DeviceNetworkMAC{{VLANUID: types.UntaggedVLANUID, MAC: "2c:c8:1b:ac:3f:c3"}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	macs, err := macStore.ListNetworkMACs(d.ID)
	if err != nil || len(macs) != 1 || macs[0].MAC != "2c:c8:1b:ac:3f:c3" {
		t.Errorf("expected a full replace, got %+v (err %v)", macs, err)
	}

	if _, err := macStore.ReplaceNetworkMACs(d.ID, []types.DeviceNetworkMAC{}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if macs, _ := macStore.ListNetworkMACs(d.ID); len(macs) != 0 {
		t.Errorf("expected the list to be cleared, got %+v", macs)
	}
}
