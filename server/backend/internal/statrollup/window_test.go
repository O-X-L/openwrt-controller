package statrollup

import (
	"testing"
	"time"

	"controller/internal/db"
	"controller/internal/types"
)

func TestResolveWindowEmptyRangeReturnsEmpty(t *testing.T) {
	store := &db.DataStore{}
	now := time.Now()

	got, err := ResolveWindow(store, []int{1}, "cpu-load", 0, now, now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("expected an empty map for from == to, got %+v", got)
	}
}

// TestResolveWindowBaseCaseReadsRawStats exercises tierIndex == -1 directly
// - the recursion's exit condition - independent of any tier/timing
// concerns.
func TestResolveWindowBaseCaseReadsRawStats(t *testing.T) {
	from := time.Now().Add(-time.Hour)
	to := time.Now()

	store := &db.DataStore{
		Stat: &db.TestMockStatStore{
			GetStatsInRangeForDevicesFunc: func(deviceIDs []int, monitorType string, gotFrom, gotTo time.Time) ([]types.Stat, error) {
				if !gotFrom.Equal(from) || !gotTo.Equal(to) {
					t.Errorf("expected range [%v,%v), got [%v,%v)", from, to, gotFrom, gotTo)
				}
				return []types.Stat{
					{ValueJSON: `{"load1":0.1}`},
					{ValueJSON: `{"load1":0.3}`},
				}, nil
			},
		},
	}

	got, err := ResolveWindow(store, []int{1, 2}, "cpu-load", -1, from, to)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got["load1"].Count != 2 || got["load1"].Min != 0.1 || got["load1"].Max != 0.3 {
		t.Errorf("unexpected result: %+v", got["load1"])
	}
}

// TestResolveWindowFullyClosedRangeNeverTouchesFinerTiers proves a window
// safely in the past (both from and to well before the current bucket)
// resolves entirely from the requested tier's own rollups, without ever
// recursing into a finer tier or raw data.
func TestResolveWindowFullyClosedRangeNeverTouchesFinerTiers(t *testing.T) {
	to := time.Now().Add(-48 * time.Hour) // safely closed at every tier
	from := to.Add(-time.Hour)

	store := &db.DataStore{
		StatRollup: &db.TestMockStatRollupStore{
			GetRollupsForDevicesInRangeFunc: func(deviceIDs []int, monitorType, granularity string, gotFrom, gotTo time.Time) ([]types.StatRollup, error) {
				if granularity != "1d" {
					t.Fatalf("expected only the requested tier (1d) to be queried, got %q", granularity)
				}
				return []types.StatRollup{
					{BucketStart: from, ValueJSON: `{"load1":{"sum":1,"count":1,"min":1,"max":1}}`},
				}, nil
			},
		},
		Stat: &db.TestMockStatStore{
			GetStatsInRangeForDevicesFunc: func(deviceIDs []int, monitorType string, from, to time.Time) ([]types.Stat, error) {
				t.Fatalf("expected no raw-data read for a fully-closed historical range")
				return nil, nil
			},
		},
	}

	got, err := ResolveWindow(store, []int{1}, "cpu-load", TierIndex("1d"), from, to)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got["load1"].Count != 1 {
		t.Errorf("expected the rollup row's value, got %+v", got["load1"])
	}
}

// TestResolveWindowReachingNowFallsBackToRawData proves a window that
// extends up to "now" recurses all the way down to raw data for the sliver
// past every rollup tier's own closed boundary - the tail-fill this
// function exists for.
func TestResolveWindowReachingNowFallsBackToRawData(t *testing.T) {
	from := time.Now().Add(-2 * time.Hour)
	to := time.Now()

	rawCalled := false
	store := &db.DataStore{
		StatRollup: &db.TestMockStatRollupStore{
			GetRollupsForDevicesInRangeFunc: func(deviceIDs []int, monitorType, granularity string, gotFrom, gotTo time.Time) ([]types.StatRollup, error) {
				// closed portion of whichever tier is being read - no data,
				// only the raw fallback contributes a value in this test.
				return nil, nil
			},
		},
		Stat: &db.TestMockStatStore{
			GetStatsInRangeForDevicesFunc: func(deviceIDs []int, monitorType string, gotFrom, gotTo time.Time) ([]types.Stat, error) {
				rawCalled = true
				return []types.Stat{{ValueJSON: `{"load1":0.42}`}}, nil
			},
		},
	}

	got, err := ResolveWindow(store, []int{1}, "cpu-load", TierIndex("1d"), from, to)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !rawCalled {
		t.Fatalf("expected the recursion to reach raw data for the still-open tail")
	}
	if got["load1"].Count != 1 || got["load1"].Sum != 0.42 {
		t.Errorf("expected the raw fallback's value to be reflected, got %+v", got["load1"])
	}
}

// TestResolveWindowPerDeviceKeepsDevicesSeparate proves the per-device
// variant (used for a group total) resolves raw data into one accumulator
// per device instead of combining them - the whole reason it exists.
func TestResolveWindowPerDeviceKeepsDevicesSeparate(t *testing.T) {
	from := time.Now().Add(-time.Hour)
	to := time.Now()

	store := &db.DataStore{
		Stat: &db.TestMockStatStore{
			GetStatsInRangeForDevicesFunc: func(deviceIDs []int, monitorType string, gotFrom, gotTo time.Time) ([]types.Stat, error) {
				return []types.Stat{
					{DeviceID: 1, ValueJSON: `{"count":4}`},
					{DeviceID: 1, ValueJSON: `{"count":6}`},
					{DeviceID: 2, ValueJSON: `{"count":5}`},
				}, nil
			},
		},
	}

	got, err := ResolveWindowPerDevice(store, []int{1, 2}, "wifi-clients", -1, from, to)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("expected one accumulator per device, got %d", len(got))
	}
	// device 1: two samples (4 and 6) -> avg 5; device 2: one sample (5).
	if got[1]["count"].Avg() != 5 || got[2]["count"].Avg() != 5 {
		t.Errorf("expected per-device averages 5 and 5, got %+v / %+v", got[1]["count"], got[2]["count"])
	}
	if got[1]["count"].Sum != 10 {
		t.Errorf("device 1's sum over samples is 10, got %v", got[1]["count"].Sum)
	}
}
