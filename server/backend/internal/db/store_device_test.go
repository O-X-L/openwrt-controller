package db

import (
	"testing"
	"time"

	"controller/internal/types"
)

func newTestDeviceStore(t *testing.T) *DefaultDeviceStore {
	t.Helper()
	return &DefaultDeviceStore{DB: newTestDB(t)}
}

func TestAddDevice(t *testing.T) {
	store := newTestDeviceStore(t)
	groupID := newTestDefaultGroupID(t, store.DB)

	device, err := store.AddDevice("router-1", "abc123", "hash", groupID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if device.ID == 0 || device.ConnectID != "abc123" {
		t.Errorf("unexpected device: %+v", device)
	}
	if device.LastHeartbeatAt != nil {
		t.Errorf("expected nil LastHeartbeatAt for a fresh device")
	}
}

func TestGetDeviceByIDNotFound(t *testing.T) {
	store := newTestDeviceStore(t)
	if _, err := store.GetDeviceByID(42); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestListDeviceModels(t *testing.T) {
	store := newTestDeviceStore(t)
	groupID := newTestDefaultGroupID(t, store.DB)

	// three devices: two on model A, one on model B, one still unmanaged (no model)
	for _, d := range []struct {
		name, connectID string
		model           *string
	}{
		{"a1", "ca1", strPtr("Model A")},
		{"a2", "ca2", strPtr("Model A")},
		{"b1", "cb1", strPtr("Model B")},
		{"u1", "cu1", nil},
	} {
		dev, err := store.AddDevice(d.name, d.connectID, "hash", groupID)
		if err != nil {
			t.Fatalf("setup: %v", err)
		}
		if d.model != nil {
			if err := store.UpdateDeviceModel(dev.ID, *d.model); err != nil {
				t.Fatalf("setup: %v", err)
			}
		}
	}

	models, err := store.ListDeviceModels()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(models) != 2 || models[0] != "Model A" || models[1] != "Model B" {
		t.Fatalf("expected distinct sorted [Model A Model B], got %v", models)
	}
}

func TestGetDeviceByConnectIDFound(t *testing.T) {
	store := newTestDeviceStore(t)
	groupID := newTestDefaultGroupID(t, store.DB)
	if _, err := store.AddDevice("router-1", "abc123", "hash", groupID); err != nil {
		t.Fatalf("setup: %v", err)
	}
	heartbeat := time.Now().Add(-time.Minute).Truncate(time.Second)
	if err := store.UpdateDeviceHeartbeat("abc123", 100, `{"total":1}`, heartbeat); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := store.UpdateDeviceMACAddress("abc123", "aa:bb"); err != nil {
		t.Fatalf("setup: %v", err)
	}

	device, err := store.GetDeviceByConnectID("abc123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if device.MACAddress != "aa:bb" || device.LastHeartbeatUptime != 100 {
		t.Errorf("unexpected device: %+v", device)
	}
	if device.LastHeartbeatAt == nil || !device.LastHeartbeatAt.Equal(heartbeat) {
		t.Errorf("expected LastHeartbeatAt to be set to %v, got %v", heartbeat, device.LastHeartbeatAt)
	}
}

func TestGetDeviceConnectKeyHashNotFound(t *testing.T) {
	store := newTestDeviceStore(t)

	if _, err := store.GetDeviceConnectKeyHash("missing"); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestGetDeviceConnectKeyHashFound(t *testing.T) {
	store := newTestDeviceStore(t)
	groupID := newTestDefaultGroupID(t, store.DB)
	if _, err := store.AddDevice("router-1", "abc123", "argon2-hash", groupID); err != nil {
		t.Fatalf("setup: %v", err)
	}

	hash, err := store.GetDeviceConnectKeyHash("abc123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if hash != "argon2-hash" {
		t.Errorf("expected hash %q, got %q", "argon2-hash", hash)
	}
}

func TestListDevicesEmpty(t *testing.T) {
	store := newTestDeviceStore(t)

	devices, err := store.ListDevices()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if devices == nil || len(devices) != 0 {
		t.Errorf("expected an empty (non-nil) slice, got %+v", devices)
	}
}

func TestListDevicesOrdersByID(t *testing.T) {
	store := newTestDeviceStore(t)
	groupID := newTestDefaultGroupID(t, store.DB)
	if _, err := store.AddDevice("router-1", "a1", "h1", groupID); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := store.AddDevice("router-2", "a2", "h2", groupID); err != nil {
		t.Fatalf("setup: %v", err)
	}

	devices, err := store.ListDevices()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(devices) != 2 || devices[0].ConnectID != "a1" || devices[1].ConnectID != "a2" {
		t.Errorf("unexpected order: %+v", devices)
	}
}

func TestListDevicesByGroupsFiltersToRequestedGroups(t *testing.T) {
	store := newTestDeviceStore(t)
	defaultGroupID := newTestDefaultGroupID(t, store.DB)
	groupStore := &DefaultGroupStore{DB: store.DB}
	otherGroup, err := groupStore.AddGroup(defaultGroupID, "Other")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	if _, err := store.AddDevice("router-default", "a1", "h1", defaultGroupID); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := store.AddDevice("router-other", "a2", "h2", otherGroup.ID); err != nil {
		t.Fatalf("setup: %v", err)
	}

	devices, err := store.ListDevicesByGroups([]int{otherGroup.ID})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(devices) != 1 || devices[0].ConnectID != "a2" {
		t.Errorf("expected only the device in the requested group, got %+v", devices)
	}
}

func TestListDevicesByGroupsUnionsMultipleGroups(t *testing.T) {
	store := newTestDeviceStore(t)
	defaultGroupID := newTestDefaultGroupID(t, store.DB)
	groupStore := &DefaultGroupStore{DB: store.DB}
	otherGroup, err := groupStore.AddGroup(defaultGroupID, "Other")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	if _, err := store.AddDevice("router-default", "a1", "h1", defaultGroupID); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := store.AddDevice("router-other", "a2", "h2", otherGroup.ID); err != nil {
		t.Fatalf("setup: %v", err)
	}

	devices, err := store.ListDevicesByGroups([]int{defaultGroupID, otherGroup.ID})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(devices) != 2 {
		t.Errorf("expected devices from both groups, got %+v", devices)
	}
}

func TestListDevicesByGroupsNoMatchesReturnsEmpty(t *testing.T) {
	store := newTestDeviceStore(t)
	defaultGroupID := newTestDefaultGroupID(t, store.DB)
	groupStore := &DefaultGroupStore{DB: store.DB}
	emptyGroup, err := groupStore.AddGroup(defaultGroupID, "Empty")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := store.AddDevice("router-default", "a1", "h1", defaultGroupID); err != nil {
		t.Fatalf("setup: %v", err)
	}

	devices, err := store.ListDevicesByGroups([]int{emptyGroup.ID})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if devices == nil || len(devices) != 0 {
		t.Errorf("expected an empty (non-nil) slice, got %+v", devices)
	}
}

func TestDeleteDeviceNotFound(t *testing.T) {
	store := newTestDeviceStore(t)

	if err := store.DeleteDevice(99); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestDeleteDeviceSuccess(t *testing.T) {
	store := newTestDeviceStore(t)
	e, err := store.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, store.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	if err := store.DeleteDevice(e.ID); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err := store.GetDeviceByID(e.ID); err != ErrNotFound {
		t.Fatalf("expected device to be gone, got err=%v", err)
	}
}

func TestDeleteDeviceRevokesItsCertificate(t *testing.T) {
	store := newTestDeviceStore(t)
	e, err := store.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, store.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	if revoked, err := store.IsCertRevoked(e.ConnectID); err != nil || revoked {
		t.Fatalf("expected connect_id not revoked before deletion, got revoked=%v err=%v", revoked, err)
	}

	if err := store.DeleteDevice(e.ID); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	revoked, err := store.IsCertRevoked(e.ConnectID)
	if err != nil {
		t.Fatalf("unexpected error checking revocation: %v", err)
	}
	if !revoked {
		t.Fatalf("expected connect_id to be revoked after DeleteDevice")
	}
}

// The revocation record has to survive the device row itself being gone -
// that's the whole point of keeping it in its own table (see
// types.RevokedCertificate).
func TestIsCertRevokedSurvivesDeviceAlreadyDeleted(t *testing.T) {
	store := newTestDeviceStore(t)
	e, err := store.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, store.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := store.DeleteDevice(e.ID); err != nil {
		t.Fatalf("setup: %v", err)
	}

	if _, err := store.GetDeviceByID(e.ID); err != ErrNotFound {
		t.Fatalf("expected device row to be gone, got err=%v", err)
	}
	if revoked, err := store.IsCertRevoked(e.ConnectID); err != nil || !revoked {
		t.Fatalf("expected connect_id to still read as revoked, got revoked=%v err=%v", revoked, err)
	}
}

func TestIsCertRevokedFalseForUnknownConnectID(t *testing.T) {
	store := newTestDeviceStore(t)

	revoked, err := store.IsCertRevoked("never-onboarded")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if revoked {
		t.Fatalf("expected an unknown connect_id to not be revoked")
	}
}

func TestUpdateDeviceHeartbeat(t *testing.T) {
	store := newTestDeviceStore(t)
	if _, err := store.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, store.DB)); err != nil {
		t.Fatalf("setup: %v", err)
	}

	now := time.Now().Truncate(time.Second)
	if err := store.UpdateDeviceHeartbeat("abc123", 120, `{"total":1}`, now); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	device, err := store.GetDeviceByConnectID("abc123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if device.LastHeartbeatUptime != 120 || device.LastHeartbeatMemRaw != `{"total":1}` {
		t.Errorf("unexpected device: %+v", device)
	}
}

func TestUpdateDeviceHeartbeatNotFound(t *testing.T) {
	store := newTestDeviceStore(t)

	if err := store.UpdateDeviceHeartbeat("missing", 1, "{}", time.Now()); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestUpdateDeviceLastConfigUpdate(t *testing.T) {
	store := newTestDeviceStore(t)
	d, err := store.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, store.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if d.LastConfigUpdateAt != nil {
		t.Fatalf("expected a new device to have no config update yet, got %v", d.LastConfigUpdateAt)
	}

	// A non-UTC time must come back as the same instant.
	at := time.Date(2026, 10, 31, 18, 30, 0, 0, time.FixedZone("CET", 3600))
	if err := store.UpdateDeviceLastConfigUpdate("abc123", at, "hash-1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got, err := store.GetDeviceByID(d.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.LastConfigUpdateAt == nil || !got.LastConfigUpdateAt.Equal(at) {
		t.Errorf("expected %v, got %v", at, got.LastConfigUpdateAt)
	}
	if got.LastConfigHash != "hash-1" {
		t.Errorf("expected the config hash to be stored, got %q", got.LastConfigHash)
	}
}

func TestUpdateDeviceLastConfigUpdateNotFound(t *testing.T) {
	store := newTestDeviceStore(t)
	if err := store.UpdateDeviceLastConfigUpdate("missing", time.Now(), "h"); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestUpdateDeviceMACAddressNotFound(t *testing.T) {
	store := newTestDeviceStore(t)

	if err := store.UpdateDeviceMACAddress("missing", "aa:bb:cc"); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestUpdateDeviceModelLinksDevice(t *testing.T) {
	store := newTestDeviceStore(t)
	device, err := store.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, store.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if device.Model != nil {
		t.Fatalf("expected a freshly-added device to be unmanaged (nil Model), got %+v", device)
	}

	if err := store.UpdateDeviceModel(device.ID, "Zyxel NWA50AX"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err := store.GetDeviceByID(device.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.Model == nil || *got.Model != "Zyxel NWA50AX" {
		t.Errorf("expected the device to be linked to Zyxel NWA50AX, got %+v", got)
	}
}

func TestUpdateDeviceModelNotFound(t *testing.T) {
	store := newTestDeviceStore(t)

	if err := store.UpdateDeviceModel(999, "Zyxel NWA50AX"); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestUpdateDeviceGroupMovesDevice(t *testing.T) {
	store := newTestDeviceStore(t)
	device, err := store.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, store.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	other := types.Group{PrettyName: "other"}
	if err := store.DB.Create(&other).Error; err != nil {
		t.Fatalf("setup: %v", err)
	}

	if err := store.UpdateDeviceGroup(device.ID, other.ID); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err := store.GetDeviceByID(device.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.GroupID != other.ID {
		t.Errorf("expected group %d, got %d", other.ID, got.GroupID)
	}
}

func TestUpdateDeviceGroupNotFound(t *testing.T) {
	store := newTestDeviceStore(t)

	if err := store.UpdateDeviceGroup(999, 1); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestSetDeviceOnlineNotFound(t *testing.T) {
	store := newTestDeviceStore(t)

	if err := store.SetDeviceOnline("missing", time.Now()); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestSetDeviceOfflineNotFound(t *testing.T) {
	store := newTestDeviceStore(t)

	if err := store.SetDeviceOffline("missing", time.Now()); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestSetDeviceOnlineMarksDeviceOnline(t *testing.T) {
	store := newTestDeviceStore(t)
	e, err := store.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, store.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if e.Online {
		t.Fatalf("expected a freshly-added device to start offline")
	}

	at := time.Now().Truncate(time.Second)
	if err := store.SetDeviceOnline("abc123", at); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err := store.GetDeviceByID(e.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !got.Online {
		t.Errorf("expected device to be online")
	}
	if got.LastOnlineChangeAt == nil || !got.LastOnlineChangeAt.Equal(at) {
		t.Errorf("expected LastOnlineChangeAt to be %v, got %v", at, got.LastOnlineChangeAt)
	}
}

func TestSetDeviceOnlineIsIdempotentNoOpWhenAlreadyOnline(t *testing.T) {
	store := newTestDeviceStore(t)
	e, err := store.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, store.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	first := time.Now().Add(-time.Minute).Truncate(time.Second)
	if err := store.SetDeviceOnline("abc123", first); err != nil {
		t.Fatalf("setup: %v", err)
	}

	second := time.Now().Truncate(time.Second)
	if err := store.SetDeviceOnline("abc123", second); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err := store.GetDeviceByID(e.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.LastOnlineChangeAt == nil || !got.LastOnlineChangeAt.Equal(first) {
		t.Errorf("expected the no-op second call to leave LastOnlineChangeAt at %v, got %v", first, got.LastOnlineChangeAt)
	}
}

func TestSetDeviceOfflineIsIdempotentNoOpWhenAlreadyOffline(t *testing.T) {
	store := newTestDeviceStore(t)
	e, err := store.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, store.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	if err := store.SetDeviceOffline("abc123", time.Now()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err := store.GetDeviceByID(e.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.LastOnlineChangeAt != nil {
		t.Errorf("expected a no-op offline call on an already-offline device to leave LastOnlineChangeAt nil, got %v", got.LastOnlineChangeAt)
	}
}

func TestSetDeviceOnlineThenOfflineOpensAndClosesOneTransition(t *testing.T) {
	store := newTestDeviceStore(t)
	e, err := store.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, store.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	online := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := store.SetDeviceOnline("abc123", online); err != nil {
		t.Fatalf("setup: %v", err)
	}

	transitionStore := &DefaultOnlineTransitionStore{DB: store.DB}
	transitions, err := transitionStore.ListOnlineTransitions(e.ID, online.Add(-time.Hour), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(transitions) != 0 {
		t.Fatalf("expected no transitions yet (device never went offline), got %+v", transitions)
	}

	offline := online.Add(10 * time.Minute)
	if err := store.SetDeviceOffline("abc123", offline); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	transitions, err = transitionStore.ListOnlineTransitions(e.ID, online.Add(-time.Hour), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(transitions) != 1 {
		t.Fatalf("expected exactly one open transition, got %+v", transitions)
	}
	if !transitions[0].WentOfflineAt.Equal(offline) || transitions[0].CameBackOnlineAt != nil {
		t.Errorf("expected an open transition starting at %v, got %+v", offline, transitions[0])
	}

	backOnline := offline.Add(5 * time.Minute)
	if err := store.SetDeviceOnline("abc123", backOnline); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	transitions, err = transitionStore.ListOnlineTransitions(e.ID, online.Add(-time.Hour), time.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(transitions) != 1 {
		t.Fatalf("expected the same single transition, now closed, got %+v", transitions)
	}
	if transitions[0].CameBackOnlineAt == nil || !transitions[0].CameBackOnlineAt.Equal(backOnline) {
		t.Errorf("expected CameBackOnlineAt to be %v, got %+v", backOnline, transitions[0].CameBackOnlineAt)
	}
}

func TestListStaleOnlineDevicesReturnsOnlyStaleOnlineDevices(t *testing.T) {
	store := newTestDeviceStore(t)
	groupID := newTestDefaultGroupID(t, store.DB)
	now := time.Now().Truncate(time.Second)
	cutoff := now.Add(-2 * time.Minute)

	stale, err := store.AddDevice("router-stale", "stale", "hash", groupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := store.SetDeviceOnline(stale.ConnectID, now.Add(-time.Hour)); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := store.UpdateDeviceHeartbeat(stale.ConnectID, 1, "{}", now.Add(-10*time.Minute)); err != nil {
		t.Fatalf("setup: %v", err)
	}

	fresh, err := store.AddDevice("router-fresh", "fresh", "hash", groupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := store.SetDeviceOnline(fresh.ConnectID, now.Add(-time.Hour)); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := store.UpdateDeviceHeartbeat(fresh.ConnectID, 1, "{}", now.Add(-time.Second)); err != nil {
		t.Fatalf("setup: %v", err)
	}

	if _, err := store.AddDevice("router-offline", "offline", "hash", groupID); err != nil {
		t.Fatalf("setup: %v", err)
	}

	staleDevices, err := store.ListStaleOnlineDevices(cutoff)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(staleDevices) != 1 || staleDevices[0].ConnectID != "stale" {
		t.Errorf("expected only the stale-heartbeat online device, got %+v", staleDevices)
	}
}

func TestListStaleOnlineDevicesFallsBackToLastOnlineChangeAtWithNoHeartbeat(t *testing.T) {
	store := newTestDeviceStore(t)
	groupID := newTestDefaultGroupID(t, store.DB)
	now := time.Now().Truncate(time.Second)

	d, err := store.AddDevice("router-1", "abc123", "hash", groupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := store.SetDeviceOnline(d.ConnectID, now.Add(-time.Hour)); err != nil {
		t.Fatalf("setup: %v", err)
	}

	stale, err := store.ListStaleOnlineDevices(now.Add(-time.Minute))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(stale) != 1 || stale[0].ConnectID != "abc123" {
		t.Errorf("expected the never-heartbeated device to be stale via LastOnlineChangeAt, got %+v", stale)
	}
}

// newFixedNonUTCTime returns a deterministic, non-wall-clock-dependent
// instant in a real non-UTC zone (America/New_York, -04:00 in September) -
// used to prove SetDeviceOnline/SetDeviceOffline/UpdateDeviceHeartbeat
// actually normalize to UTC before writing, per their own doc comments.
// Deliberately not time.Now().In(loc): a fixed instant makes the assertion
// below reproducible regardless of what wall-clock hour the suite happens
// to run at - unlike a live TZ env var experiment, a naive
// SQLite-TEXT-comparison bug here doesn't reproduce at every hour of the
// day (the date/hour digits of a shifted-but-unnormalized offset string
// only sort incorrectly against a UTC bound for certain hour ranges), so a
// wall-clock-dependent test would only be flaky, not reliably red.
func newFixedNonUTCTime(t *testing.T) time.Time {
	t.Helper()
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skipf("tzdata not available: %v", err)
	}
	return time.Date(2026, 9, 9, 23, 30, 0, 0, loc)
}

// TestSetDeviceOnlineNormalizesNonUTCInputToUTC proves the real bug a
// non-UTC end-to-end run surfaced: SetDeviceOnline must store
// LastOnlineChangeAt/came_back_online_at normalized to UTC, not whatever
// Location the caller's time.Time happened to carry (mqttservice.
// deviceAuthHook passes a bare time.Now(), whose Location is the host's
// local zone) - SQLite stores time.Time as TEXT and compares it lexically,
// so an unnormalized offset is silently invisible to any later UTC-zoned
// range query (db.OnlineTransitionStore.ListOnlineTransitions,
// stat.HandleGetOnlineHistory) on any host whose local zone isn't already
// UTC.
func TestSetDeviceOnlineNormalizesNonUTCInputToUTC(t *testing.T) {
	store := newTestDeviceStore(t)
	e, err := store.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, store.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	nonUTC := newFixedNonUTCTime(t)
	if err := store.SetDeviceOnline("abc123", nonUTC); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err := store.GetDeviceByID(e.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.LastOnlineChangeAt == nil || !got.LastOnlineChangeAt.Equal(nonUTC) {
		t.Fatalf("expected LastOnlineChangeAt to represent the same instant as %v, got %v", nonUTC, got.LastOnlineChangeAt)
	}

	// The actual regression: a UTC-zoned range query spanning the instant
	// must find it, regardless of what Location the original caller used.
	transitionStore := &DefaultOnlineTransitionStore{DB: store.DB}
	if err := store.SetDeviceOffline("abc123", nonUTC.Add(time.Hour)); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := store.SetDeviceOnline("abc123", nonUTC.Add(2*time.Hour)); err != nil {
		t.Fatalf("setup: %v", err)
	}
	transitions, err := transitionStore.ListOnlineTransitions(e.ID, nonUTC.UTC(), nonUTC.Add(3*time.Hour).UTC())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(transitions) != 1 {
		t.Fatalf("expected the transition to be found by a UTC-zoned range query spanning it, got %+v (this is exactly the bug a non-UTC host surfaced end-to-end)", transitions)
	}
}

// TestSetDeviceOfflineNormalizesNonUTCInputToUTC mirrors
// TestSetDeviceOnlineNormalizesNonUTCInputToUTC for the offline write path
// - went_offline_at must be UTC-comparable too.
func TestSetDeviceOfflineNormalizesNonUTCInputToUTC(t *testing.T) {
	store := newTestDeviceStore(t)
	e, err := store.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, store.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	nonUTC := newFixedNonUTCTime(t)
	if err := store.SetDeviceOnline("abc123", nonUTC); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := store.SetDeviceOffline("abc123", nonUTC.Add(time.Hour)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err := store.GetDeviceByID(e.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.LastOnlineChangeAt == nil || !got.LastOnlineChangeAt.Equal(nonUTC.Add(time.Hour)) {
		t.Fatalf("expected LastOnlineChangeAt to represent the same instant as %v, got %v", nonUTC.Add(time.Hour), got.LastOnlineChangeAt)
	}

	transitionStore := &DefaultOnlineTransitionStore{DB: store.DB}
	transitions, err := transitionStore.ListOnlineTransitions(e.ID, nonUTC.UTC(), nonUTC.Add(2*time.Hour).UTC())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(transitions) != 1 || transitions[0].CameBackOnlineAt != nil {
		t.Fatalf("expected one still-open transition found by a UTC-zoned range query, got %+v", transitions)
	}
}

// TestUpdateDeviceHeartbeatNormalizesNonUTCInputToUTC proves the same
// UTC-normalization requirement for the pre-existing heartbeat write path
// - ListStaleOnlineDevices (Roadmap.md's B11 heartbeat-fallback job)
// depends on this column being UTC-comparable too, which made this
// pre-existing gap load-bearing for B11's own correctness even though it
// predates it.
func TestUpdateDeviceHeartbeatNormalizesNonUTCInputToUTC(t *testing.T) {
	store := newTestDeviceStore(t)
	if _, err := store.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, store.DB)); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := store.SetDeviceOnline("abc123", newFixedNonUTCTime(t)); err != nil {
		t.Fatalf("setup: %v", err)
	}

	nonUTC := newFixedNonUTCTime(t)
	if err := store.UpdateDeviceHeartbeat("abc123", 1, "{}", nonUTC); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err := store.GetDeviceByConnectID("abc123")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got.LastHeartbeatAt == nil || !got.LastHeartbeatAt.Equal(nonUTC) {
		t.Fatalf("expected LastHeartbeatAt to represent the same instant as %v, got %v", nonUTC, got.LastHeartbeatAt)
	}

	// A UTC-zoned cutoff just after the heartbeat must NOT consider the
	// device stale (it's not older than cutoff) - the actual regression is
	// a naive TEXT comparison getting this backwards for certain
	// non-UTC/UTC digit combinations.
	notStale, err := store.ListStaleOnlineDevices(nonUTC.Add(-time.Minute).UTC())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(notStale) != 0 {
		t.Fatalf("expected the device not to be stale yet (cutoff is before the heartbeat), got %+v", notStale)
	}

	stale, err := store.ListStaleOnlineDevices(nonUTC.Add(time.Minute).UTC())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(stale) != 1 {
		t.Fatalf("expected the device to be stale (cutoff is after the heartbeat), got %+v", stale)
	}
}

func TestUpdateDeviceCPUCores(t *testing.T) {
	store := newTestDeviceStore(t)
	d, err := store.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, store.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if d.CPUCores != 0 {
		t.Fatalf("expected a new device to have no core count yet, got %d", d.CPUCores)
	}
	if err := store.UpdateDeviceCPUCores("abc123", 4); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got, err := store.GetDeviceByID(d.ID)
	if err != nil || got.CPUCores != 4 {
		t.Errorf("expected 4 cores, got %+v (err %v)", got.CPUCores, err)
	}
}

func TestUpdateDeviceCPUCoresNotFound(t *testing.T) {
	store := newTestDeviceStore(t)
	if err := store.UpdateDeviceCPUCores("missing", 4); err != ErrNotFound {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestUpdateDeviceIPAddresses(t *testing.T) {
	store := newTestDeviceStore(t)
	d, err := store.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, store.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if got, _ := store.GetDeviceByID(d.ID); len(got.IPAddresses) != 0 {
		t.Fatalf("expected a new device to have no addresses, got %+v", got.IPAddresses)
	}
	ips := []types.DeviceIP{{Interface: "br-lan", Address: "192.168.1.5", Prefix: 24, Family: "ipv4"}}
	if err := store.UpdateDeviceIPAddresses(d.ID, ips); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	got, err := store.GetDeviceByID(d.ID)
	if err != nil || len(got.IPAddresses) != 1 || got.IPAddresses[0] != ips[0] {
		t.Fatalf("addresses not stored: %+v (err %v)", got.IPAddresses, err)
	}
	if err := store.UpdateDeviceIPAddresses(d.ID, nil); err != nil {
		t.Fatalf("unexpected error clearing: %v", err)
	}
	if got, _ := store.GetDeviceByID(d.ID); len(got.IPAddresses) != 0 {
		t.Errorf("expected the addresses to be cleared, got %+v", got.IPAddresses)
	}
	if err := store.UpdateDeviceIPAddresses(9999, ips); err != ErrNotFound {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestListAllStaticIPsSpansDevices(t *testing.T) {
	devices := newTestDeviceStore(t)
	gid := newTestDefaultGroupID(t, devices.DB)
	a, _ := devices.AddDevice("a", "ca", "h", gid)
	b, _ := devices.AddDevice("b", "cb", "h", gid)
	ips := &DefaultDeviceStaticIPStore{DB: devices.DB}
	for _, d := range []types.Device{a, b} {
		if _, err := ips.ReplaceStaticIPs(d.ID, []types.DeviceStaticIP{{VLANUID: "", Address: "10.0.0." + string(rune('1'+d.ID%8)) + "/24"}}); err != nil {
			t.Fatal(err)
		}
	}
	all, err := ips.ListAllStaticIPs()
	if err != nil || len(all) != 2 || all[0].DeviceID == all[1].DeviceID {
		t.Fatalf("expected one entry per device, got %+v (err %v)", all, err)
	}
}
