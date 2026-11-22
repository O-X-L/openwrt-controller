package db

import (
	"testing"
	"time"

	"controller/internal/types"
)

func newTestStatRollupStore(t *testing.T) (*DefaultStatRollupStore, *DefaultDeviceStore) {
	t.Helper()
	d := newTestDB(t)
	return &DefaultStatRollupStore{DB: d}, &DefaultDeviceStore{DB: d}
}

// TestAddRollupsAndGetRollupsInRangeNormalizeAcrossTimezones is the
// StatRollup-side counterpart to store_stat_test.go's identically-named
// test - see its comment for the confirmed cross-dialect bug this guards
// against.
func TestAddRollupsAndGetRollupsInRangeNormalizeAcrossTimezones(t *testing.T) {
	rollupStore, deviceStore := newTestStatRollupStore(t)
	groupID := newTestDefaultGroupID(t, deviceStore.DB)
	d, err := deviceStore.AddDevice("router-1", "abc123", "hash", groupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	loc := time.FixedZone("TEST+2", 2*3600)
	localBucketStart := time.Date(2026, 8, 1, 14, 0, 0, 0, loc) // == 12:00 UTC

	if err := rollupStore.AddRollups([]types.StatRollup{
		{DeviceID: d.ID, MonitorType: "cpu-load", Granularity: "1h", BucketStart: localBucketStart, ValueJSON: "{}"},
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	utcFrom := time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC)
	utcTo := time.Date(2026, 8, 1, 13, 0, 0, 0, time.UTC)

	got, err := rollupStore.GetRollupsInRange("cpu-load", "1h", utcFrom, utcTo)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected the non-UTC-zoned rollup to be found by a UTC-zoned range query (same instant), got %d rows", len(got))
	}
	if !got[0].BucketStart.Equal(localBucketStart) {
		t.Errorf("expected the stored instant to still equal what was written, got %v want %v", got[0].BucketStart, localBucketStart)
	}
}

func TestAddRollupsAndGetRollupsInRange(t *testing.T) {
	rollupStore, deviceStore := newTestStatRollupStore(t)
	groupID := newTestDefaultGroupID(t, deviceStore.DB)
	d, err := deviceStore.AddDevice("router-1", "abc123", "hash", groupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	base := time.Now().Truncate(time.Minute)
	rows := []types.StatRollup{
		{DeviceID: d.ID, MonitorType: "cpu-load", Granularity: "5m", BucketStart: base, ValueJSON: `{"load1":{"sum":1,"count":1,"min":1,"max":1}}`},
		{DeviceID: d.ID, MonitorType: "cpu-load", Granularity: "5m", BucketStart: base.Add(5 * time.Minute), ValueJSON: `{"load1":{"sum":2,"count":1,"min":2,"max":2}}`},
	}
	if err := rollupStore.AddRollups(rows); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err := rollupStore.GetRollupsInRange("cpu-load", "5m", base, base.Add(10*time.Minute))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 rows, got %d: %+v", len(got), got)
	}
}

func TestAddRollupsEmptyIsNoop(t *testing.T) {
	rollupStore, _ := newTestStatRollupStore(t)
	if err := rollupStore.AddRollups(nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestGetLatestRollupBucketStartNoneYetReturnsNil(t *testing.T) {
	rollupStore, _ := newTestStatRollupStore(t)

	got, err := rollupStore.GetLatestRollupBucketStart("cpu-load", "5m")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != nil {
		t.Errorf("expected nil, got %v", got)
	}
}

func TestGetLatestRollupBucketStartReturnsNewest(t *testing.T) {
	rollupStore, deviceStore := newTestStatRollupStore(t)
	groupID := newTestDefaultGroupID(t, deviceStore.DB)
	d, err := deviceStore.AddDevice("router-1", "abc123", "hash", groupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	older := time.Now().Add(-time.Hour).Truncate(time.Minute)
	newer := time.Now().Truncate(time.Minute)
	if err := rollupStore.AddRollups([]types.StatRollup{
		{DeviceID: d.ID, MonitorType: "cpu-load", Granularity: "5m", BucketStart: older, ValueJSON: "{}"},
		{DeviceID: d.ID, MonitorType: "cpu-load", Granularity: "5m", BucketStart: newer, ValueJSON: "{}"},
	}); err != nil {
		t.Fatalf("setup: %v", err)
	}

	got, err := rollupStore.GetLatestRollupBucketStart("cpu-load", "5m")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got == nil || !got.Equal(newer) {
		t.Errorf("expected %v, got %v", newer, got)
	}
}

func TestGetEarliestRollupBucketStartReturnsOldest(t *testing.T) {
	rollupStore, deviceStore := newTestStatRollupStore(t)
	groupID := newTestDefaultGroupID(t, deviceStore.DB)
	d, err := deviceStore.AddDevice("router-1", "abc123", "hash", groupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	older := time.Now().Add(-time.Hour).Truncate(time.Minute)
	newer := time.Now().Truncate(time.Minute)
	if err := rollupStore.AddRollups([]types.StatRollup{
		{DeviceID: d.ID, MonitorType: "cpu-load", Granularity: "1h", BucketStart: newer, ValueJSON: "{}"},
		{DeviceID: d.ID, MonitorType: "cpu-load", Granularity: "1h", BucketStart: older, ValueJSON: "{}"},
	}); err != nil {
		t.Fatalf("setup: %v", err)
	}

	got, err := rollupStore.GetEarliestRollupBucketStart("cpu-load", "1h")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got == nil || !got.Equal(older) {
		t.Errorf("expected %v, got %v", older, got)
	}
}

func TestGetRollupsForDevicesInRangeFiltersToRequestedDevices(t *testing.T) {
	rollupStore, deviceStore := newTestStatRollupStore(t)
	groupID := newTestDefaultGroupID(t, deviceStore.DB)
	d1, err := deviceStore.AddDevice("router-1", "abc123", "hash", groupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	d2, err := deviceStore.AddDevice("router-2", "abc456", "hash", groupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	base := time.Now().Truncate(time.Minute)
	if err := rollupStore.AddRollups([]types.StatRollup{
		{DeviceID: d1.ID, MonitorType: "cpu-load", Granularity: "5m", BucketStart: base, ValueJSON: "{}"},
		{DeviceID: d2.ID, MonitorType: "cpu-load", Granularity: "5m", BucketStart: base, ValueJSON: "{}"},
	}); err != nil {
		t.Fatalf("setup: %v", err)
	}

	got, err := rollupStore.GetRollupsForDevicesInRange([]int{d1.ID}, "cpu-load", "5m", base, base.Add(time.Minute))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 1 || got[0].DeviceID != d1.ID {
		t.Errorf("expected only d1's row, got %+v", got)
	}
}

func TestGetRollupsForDevicesInRangeEmptyDeviceIDs(t *testing.T) {
	rollupStore, _ := newTestStatRollupStore(t)

	got, err := rollupStore.GetRollupsForDevicesInRange(nil, "cpu-load", "5m", time.Now().Add(-time.Hour), time.Now())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Errorf("expected an empty, non-nil slice, got %+v", got)
	}
}

func TestDeleteRollupsOlderThanPurgesOnlyThatGranularity(t *testing.T) {
	rollupStore, deviceStore := newTestStatRollupStore(t)
	groupID := newTestDefaultGroupID(t, deviceStore.DB)
	d, err := deviceStore.AddDevice("router-1", "abc123", "hash", groupID)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	old := time.Now().Add(-48 * time.Hour).Truncate(time.Minute)
	if err := rollupStore.AddRollups([]types.StatRollup{
		{DeviceID: d.ID, MonitorType: "cpu-load", Granularity: "5m", BucketStart: old, ValueJSON: "{}"},
		// Same old bucket_start, but a different (coarser) granularity -
		// must survive a purge scoped to "5m".
		{DeviceID: d.ID, MonitorType: "cpu-load", Granularity: "1h", BucketStart: old, ValueJSON: "{}"},
	}); err != nil {
		t.Fatalf("setup: %v", err)
	}

	deleted, err := rollupStore.DeleteRollupsOlderThan("5m", time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if deleted != 1 {
		t.Fatalf("expected 1 row deleted, got %d", deleted)
	}

	remaining, err := rollupStore.GetRollupsInRange("cpu-load", "1h", old.Add(-time.Minute), old.Add(time.Minute))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(remaining) != 1 {
		t.Errorf("expected the 1h-granularity row to survive, got %+v", remaining)
	}
}
