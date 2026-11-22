package db

import (
	"testing"
	"time"
)

func newTestStatStore(t *testing.T) (*DefaultStatStore, *DefaultDeviceStore) {
	t.Helper()
	d := newTestDB(t)
	return &DefaultStatStore{DB: d}, &DefaultDeviceStore{DB: d}
}

// TestAddStatAndGetStatsInRangeNormalizeAcrossTimezones guards against a
// real, confirmed cross-dialect bug: SQLite's TEXT-based time storage
// compares two time.Time values representing the exact same instant as
// *unequal* if they carry different Locations (Postgres's timestamptz
// does not have this problem - it normalizes on write). AddStat and
// GetStatsInRange both normalize to UTC internally now specifically so a
// caller passing a non-UTC-zoned time (as internal/statrollup's UTC-based
// bucket boundaries would otherwise mismatch against) still gets correct
// results on both backends.
func TestAddStatAndGetStatsInRangeNormalizeAcrossTimezones(t *testing.T) {
	statStore, deviceStore := newTestStatStore(t)
	groupID := newTestDefaultGroupID(t, deviceStore.DB)
	d, err := deviceStore.AddDevice("router-1", "abc123", "hash", groupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	// A fixed non-UTC zone (like a server running in Europe/Berlin, +02:00
	// in summer) - deliberately not time.Local, so this test's outcome
	// doesn't depend on whatever zone happens to be configured wherever it
	// runs.
	loc := time.FixedZone("TEST+2", 2*3600)
	localInstant := time.Date(2026, 8, 1, 14, 30, 0, 0, loc) // == 12:30 UTC

	if err := statStore.AddStat(d.ID, "cpu-load", `{"load1":0.5}`, localInstant); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Query using UTC-zoned range bounds for the same absolute window -
	// exactly what internal/statrollup's rollup job does.
	utcFrom := time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC)
	utcTo := time.Date(2026, 8, 1, 13, 0, 0, 0, time.UTC)

	got, err := statStore.GetStatsInRange("cpu-load", utcFrom, utcTo)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected the non-UTC-zoned stat to be found by a UTC-zoned range query (same instant), got %d rows", len(got))
	}
	if !got[0].RecordedAt.Equal(localInstant) {
		t.Errorf("expected the stored instant to still equal what was written, got %v want %v", got[0].RecordedAt, localInstant)
	}
}

func TestAddStatAndGetLastStats(t *testing.T) {
	statStore, deviceStore := newTestStatStore(t)
	e, err := deviceStore.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, deviceStore.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	base := time.Now()
	if err := statStore.AddStat(e.ID, "cpu-load", `{"load1":0.1}`, base); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := statStore.AddStat(e.ID, "cpu-load", `{"load1":0.2}`, base.Add(time.Second)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := statStore.AddStat(e.ID, "ram-usage", `{"used_percent":50}`, base); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	stats, err := statStore.GetLastStats(e.ID, "cpu-load", 10)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(stats) != 2 {
		t.Fatalf("expected 2 cpu-load stats, got %d: %+v", len(stats), stats)
	}
	if stats[0].ValueJSON != `{"load1":0.2}` || stats[1].ValueJSON != `{"load1":0.1}` {
		t.Errorf("expected most-recent-first order, got %+v", stats)
	}
}

func TestGetLastStatsRespectsLimit(t *testing.T) {
	statStore, deviceStore := newTestStatStore(t)
	e, err := deviceStore.AddDevice("router-1", "abc123", "hash", newTestDefaultGroupID(t, deviceStore.DB))
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	for i := 0; i < 5; i++ {
		if err := statStore.AddStat(e.ID, "cpu-load", "{}", time.Now()); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}

	stats, err := statStore.GetLastStats(e.ID, "cpu-load", 2)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(stats) != 2 {
		t.Errorf("expected 2 stats (limit), got %d", len(stats))
	}
}

func TestGetLastStatsEmpty(t *testing.T) {
	statStore, _ := newTestStatStore(t)

	stats, err := statStore.GetLastStats(1, "cpu-load", 10)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if stats == nil || len(stats) != 0 {
		t.Errorf("expected empty (non-nil) slice, got %+v", stats)
	}
}

func TestDeleteStatsOlderThanForGroupPurgesOnlyExpiredRows(t *testing.T) {
	statStore, deviceStore := newTestStatStore(t)
	groupID := newTestDefaultGroupID(t, deviceStore.DB)
	e, err := deviceStore.AddDevice("router-1", "abc123", "hash", groupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	now := time.Now()
	old := now.Add(-48 * time.Hour)
	recent := now.Add(-1 * time.Minute)
	if err := statStore.AddStat(e.ID, "cpu-load", `{"load1":0.1}`, old); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := statStore.AddStat(e.ID, "cpu-load", `{"load1":0.2}`, recent); err != nil {
		t.Fatalf("setup: %v", err)
	}

	deleted, err := statStore.DeleteStatsOlderThanForGroup(groupID, now.Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("expected 1 row deleted, got %d", deleted)
	}

	stats, err := statStore.GetLastStats(e.ID, "cpu-load", 10)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(stats) != 1 || stats[0].ValueJSON != `{"load1":0.2}` {
		t.Errorf("expected only the recent stat to survive, got %+v", stats)
	}
}

func TestDeleteStatsOlderThanForGroupNoMatches(t *testing.T) {
	statStore, deviceStore := newTestStatStore(t)
	groupID := newTestDefaultGroupID(t, deviceStore.DB)
	e, err := deviceStore.AddDevice("router-1", "abc123", "hash", groupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := statStore.AddStat(e.ID, "cpu-load", "{}", time.Now()); err != nil {
		t.Fatalf("setup: %v", err)
	}

	deleted, err := statStore.DeleteStatsOlderThanForGroup(groupID, time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if deleted != 0 {
		t.Errorf("expected 0 rows deleted, got %d", deleted)
	}
}

func TestGetLastStatsForDevicesReturnsOnlyLatestPerDevice(t *testing.T) {
	statStore, deviceStore := newTestStatStore(t)
	groupID := newTestDefaultGroupID(t, deviceStore.DB)
	d1, err := deviceStore.AddDevice("router-1", "abc123", "hash", groupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	d2, err := deviceStore.AddDevice("router-2", "abc456", "hash", groupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	base := time.Now()
	if err := statStore.AddStat(d1.ID, "cpu-load", `{"load1":0.1}`, base); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := statStore.AddStat(d1.ID, "cpu-load", `{"load1":0.2}`, base.Add(time.Second)); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := statStore.AddStat(d2.ID, "cpu-load", `{"load1":0.5}`, base); err != nil {
		t.Fatalf("setup: %v", err)
	}

	stats, err := statStore.GetLastStatsForDevices([]int{d1.ID, d2.ID}, "cpu-load")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(stats) != 2 {
		t.Fatalf("expected exactly one row per device, got %d: %+v", len(stats), stats)
	}
	byDevice := map[int]string{}
	for _, s := range stats {
		byDevice[s.DeviceID] = s.ValueJSON
	}
	if byDevice[d1.ID] != `{"load1":0.2}` {
		t.Errorf("expected d1's latest value, got %+v", byDevice)
	}
	if byDevice[d2.ID] != `{"load1":0.5}` {
		t.Errorf("expected d2's only value, got %+v", byDevice)
	}
}

func TestGetLastStatsForDevicesDeviceWithNoDataIsAbsent(t *testing.T) {
	statStore, deviceStore := newTestStatStore(t)
	groupID := newTestDefaultGroupID(t, deviceStore.DB)
	d1, err := deviceStore.AddDevice("router-1", "abc123", "hash", groupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	d2, err := deviceStore.AddDevice("router-2", "abc456", "hash", groupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := statStore.AddStat(d1.ID, "cpu-load", `{"load1":0.1}`, time.Now()); err != nil {
		t.Fatalf("setup: %v", err)
	}

	stats, err := statStore.GetLastStatsForDevices([]int{d1.ID, d2.ID}, "cpu-load")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(stats) != 1 || stats[0].DeviceID != d1.ID {
		t.Errorf("expected only d1's row (d2 has none), got %+v", stats)
	}
}

func TestGetLastStatsForDevicesEmptyDeviceIDs(t *testing.T) {
	statStore, _ := newTestStatStore(t)

	stats, err := statStore.GetLastStatsForDevices(nil, "cpu-load")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if stats == nil || len(stats) != 0 {
		t.Errorf("expected an empty, non-nil slice, got %+v", stats)
	}
}

func TestGetStatsInRangeReturnsAllDevicesWithinWindow(t *testing.T) {
	statStore, deviceStore := newTestStatStore(t)
	groupID := newTestDefaultGroupID(t, deviceStore.DB)
	d1, err := deviceStore.AddDevice("router-1", "abc123", "hash", groupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	d2, err := deviceStore.AddDevice("router-2", "abc456", "hash", groupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	base := time.Now().Truncate(time.Second)
	if err := statStore.AddStat(d1.ID, "cpu-load", `{"load1":0.1}`, base); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := statStore.AddStat(d2.ID, "cpu-load", `{"load1":0.2}`, base.Add(time.Minute)); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := statStore.AddStat(d1.ID, "cpu-load", `{"load1":0.9}`, base.Add(-time.Hour)); err != nil {
		t.Fatalf("setup: outside range: %v", err)
	}

	stats, err := statStore.GetStatsInRange("cpu-load", base, base.Add(2*time.Minute))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(stats) != 2 {
		t.Fatalf("expected 2 rows within range, got %d: %+v", len(stats), stats)
	}
}

func TestGetStatsInRangeForDevicesFiltersToRequestedDevices(t *testing.T) {
	statStore, deviceStore := newTestStatStore(t)
	groupID := newTestDefaultGroupID(t, deviceStore.DB)
	d1, err := deviceStore.AddDevice("router-1", "abc123", "hash", groupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	d2, err := deviceStore.AddDevice("router-2", "abc456", "hash", groupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	now := time.Now()
	if err := statStore.AddStat(d1.ID, "cpu-load", `{"load1":0.1}`, now); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := statStore.AddStat(d2.ID, "cpu-load", `{"load1":0.2}`, now); err != nil {
		t.Fatalf("setup: %v", err)
	}

	stats, err := statStore.GetStatsInRangeForDevices([]int{d1.ID}, "cpu-load", now.Add(-time.Minute), now.Add(time.Minute))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(stats) != 1 || stats[0].DeviceID != d1.ID {
		t.Errorf("expected only d1's row, got %+v", stats)
	}
}

func TestGetEarliestStatTime(t *testing.T) {
	statStore, deviceStore := newTestStatStore(t)
	groupID := newTestDefaultGroupID(t, deviceStore.DB)
	d1, err := deviceStore.AddDevice("router-1", "abc123", "hash", groupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	earliest := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	if err := statStore.AddStat(d1.ID, "cpu-load", `{"load1":0.1}`, earliest); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := statStore.AddStat(d1.ID, "cpu-load", `{"load1":0.2}`, time.Now()); err != nil {
		t.Fatalf("setup: %v", err)
	}

	got, err := statStore.GetEarliestStatTime("cpu-load")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got == nil || !got.Equal(earliest) {
		t.Errorf("expected earliest time %v, got %v", earliest, got)
	}
}

func TestGetEarliestStatTimeNoDataReturnsNil(t *testing.T) {
	statStore, _ := newTestStatStore(t)

	got, err := statStore.GetEarliestStatTime("cpu-load")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != nil {
		t.Errorf("expected nil for no data, got %v", got)
	}
}

// TestDeleteStatsOlderThanForGroupOnlyAffectsThatGroup proves the actual
// point of scoping this by group: an old stat belonging to a device in a
// *different* group must survive a purge scoped to the first group.
func TestDeleteStatsOlderThanForGroupOnlyAffectsThatGroup(t *testing.T) {
	statStore, deviceStore := newTestStatStore(t)
	groupStore := &DefaultGroupStore{DB: deviceStore.DB}
	defaultGroupID := newTestDefaultGroupID(t, deviceStore.DB)
	otherGroup, err := groupStore.AddGroup(defaultGroupID, "Other Group")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	inDefault, err := deviceStore.AddDevice("router-1", "abc123", "hash", defaultGroupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	inOther, err := deviceStore.AddDevice("router-2", "abc456", "hash", otherGroup.ID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	old := time.Now().Add(-48 * time.Hour)
	if err := statStore.AddStat(inDefault.ID, "cpu-load", `{"load1":0.1}`, old); err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := statStore.AddStat(inOther.ID, "cpu-load", `{"load1":0.2}`, old); err != nil {
		t.Fatalf("setup: %v", err)
	}

	deleted, err := statStore.DeleteStatsOlderThanForGroup(defaultGroupID, time.Now())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("expected exactly 1 row deleted (the default-group device's), got %d", deleted)
	}

	if stats, err := statStore.GetLastStats(inDefault.ID, "cpu-load", 10); err != nil || len(stats) != 0 {
		t.Errorf("expected the default-group device's old stat to be purged, got stats=%+v err=%v", stats, err)
	}
	if stats, err := statStore.GetLastStats(inOther.ID, "cpu-load", 10); err != nil || len(stats) != 1 {
		t.Errorf("expected the other group's device stat to survive, got stats=%+v err=%v", stats, err)
	}
}
