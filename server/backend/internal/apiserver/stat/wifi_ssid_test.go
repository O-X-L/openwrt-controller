package stat

import (
	"testing"
	"time"

	"controller/internal/db"
	"controller/internal/monitor"
	"controller/internal/statrollup"
	"controller/internal/types"
)

func TestBuildWifiSSIDPointsComputesTotalAndPerSSID(t *testing.T) {
	now := time.Now().UTC().Truncate(5 * time.Minute)
	from := now.Add(-30 * time.Minute)
	to := now

	perSSID, _ := monitor.MarshalFieldAccs(map[string]monitor.FieldAcc{
		"count":  {Sum: 3, Count: 1, Min: 3, Max: 3},
		"signal": {Sum: -130, Count: 2, Min: -70, Max: -60},
	})
	total, _ := monitor.MarshalFieldAccs(map[string]monitor.FieldAcc{
		"count":  {Sum: 4, Count: 1, Min: 4, Max: 4},
		"signal": {Sum: -210, Count: 3, Min: -80, Max: -60},
	})

	store := &db.DataStore{WifiSSIDStat: &db.TestMockWifiSSIDStatStore{
		GetWifiSSIDStatsForDevicesInRangeFunc: func(deviceIDs []int, granularity string, gotFrom, gotTo time.Time) ([]types.WifiSSIDStat, error) {
			return []types.WifiSSIDStat{
				{DeviceID: 1, SSID: "Office", Band: "2g", Granularity: "5m", BucketStart: from, ValueJSON: perSSID},
				{DeviceID: 1, SSID: "", Band: "", Granularity: "5m", BucketStart: from, ValueJSON: total},
			}, nil
		},
	}}

	rng := timeseriesRange{granularity: "5m", tierIndex: statrollup.TierIndex("5m"), tier: statrollup.Tiers[0], from: from, to: to}
	points, err := buildWifiSSIDPoints(store, []int{1}, rng)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(points) != 1 {
		t.Fatalf("expected one bucket, got %+v", points)
	}
	b := points[0]
	if len(b.SSIDs) != 1 || b.SSIDs[0].SSID != "Office" || b.SSIDs[0].Band != "2g" {
		t.Errorf("per-SSID series missing, got %+v", b.SSIDs)
	}
	if b.SSIDs[0].Count.Avg != 3 || b.SSIDs[0].Sum != 3 {
		t.Errorf("single device per-SSID sum should equal its average (3), got %+v", b.SSIDs[0])
	}
	if b.Total.Count.Avg != 4 || b.Total.Count.Max != 4 {
		t.Errorf("total count should be 4, got %+v", b.Total.Count)
	}
	if b.Total.Signal.Avg != -70 || b.Total.Signal.Min != -80 || b.Total.Signal.Max != -60 {
		t.Errorf("total signal should average -70 over 3 clients, got %+v", b.Total.Signal)
	}
}

func TestBuildWifiSSIDPointsSumsPerSSIDAcrossDevices(t *testing.T) {
	now := time.Now().UTC().Truncate(5 * time.Minute)
	from := now.Add(-30 * time.Minute)
	to := now

	// Device 1 averages 2 clients on "Office", device 2 averages 5 - the group's
	// per-SSID "sum" should be 7, not the 3.5 average across devices.
	d1, _ := monitor.MarshalFieldAccs(map[string]monitor.FieldAcc{
		"count": {Sum: 2, Count: 1, Min: 2, Max: 2},
	})
	d2, _ := monitor.MarshalFieldAccs(map[string]monitor.FieldAcc{
		"count": {Sum: 5, Count: 1, Min: 5, Max: 5},
	})
	d1Total, _ := monitor.MarshalFieldAccs(map[string]monitor.FieldAcc{
		"count": {Sum: 2, Count: 1, Min: 2, Max: 2},
	})
	d2Total, _ := monitor.MarshalFieldAccs(map[string]monitor.FieldAcc{
		"count": {Sum: 5, Count: 1, Min: 5, Max: 5},
	})

	store := &db.DataStore{WifiSSIDStat: &db.TestMockWifiSSIDStatStore{
		GetWifiSSIDStatsForDevicesInRangeFunc: func(deviceIDs []int, granularity string, gotFrom, gotTo time.Time) ([]types.WifiSSIDStat, error) {
			return []types.WifiSSIDStat{
				{DeviceID: 1, SSID: "Office", Band: "2g", Granularity: "5m", BucketStart: from, ValueJSON: d1},
				{DeviceID: 2, SSID: "Office", Band: "2g", Granularity: "5m", BucketStart: from, ValueJSON: d2},
				{DeviceID: 1, SSID: "", Band: "", Granularity: "5m", BucketStart: from, ValueJSON: d1Total},
				{DeviceID: 2, SSID: "", Band: "", Granularity: "5m", BucketStart: from, ValueJSON: d2Total},
			}, nil
		},
	}}

	rng := timeseriesRange{granularity: "5m", tierIndex: statrollup.TierIndex("5m"), tier: statrollup.Tiers[0], from: from, to: to}
	points, err := buildWifiSSIDPoints(store, []int{1, 2}, rng)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(points) != 1 {
		t.Fatalf("expected one bucket, got %+v", points)
	}
	b := points[0]
	if len(b.SSIDs) != 1 {
		t.Fatalf("expected one per-SSID series, got %+v", b.SSIDs)
	}
	if b.SSIDs[0].Sum != 7 {
		t.Errorf("per-SSID sum across devices should be 7, got %+v", b.SSIDs[0])
	}
	if b.SSIDs[0].Count.Avg != 3.5 {
		t.Errorf("per-SSID average across devices should be 3.5, got %+v", b.SSIDs[0])
	}
	if b.Total.Sum != 7 {
		t.Errorf("group total sum should be 7, got %+v", b.Total)
	}
}
