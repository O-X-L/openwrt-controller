package statrollup

import (
	"testing"
	"time"

	"controller/internal/db"
	"controller/internal/types"
)

func TestResolveWindowPerDeviceForTypesReadsRawStatsForEveryType(t *testing.T) {
	from := time.Now().Add(-time.Hour)
	to := time.Now()

	var askedTypes []string
	store := &db.DataStore{
		Stat: &db.TestMockStatStore{
			GetStatsInRangeForDevicesForTypesFunc: func(deviceIDs []int, monitorTypes []string, gotFrom, gotTo time.Time) ([]types.Stat, error) {
				askedTypes = monitorTypes
				var stats []types.Stat
				for _, mt := range monitorTypes {
					stats = append(stats, types.Stat{DeviceID: 1, MonitorType: mt, ValueJSON: `{"load1":0.5}`})
				}
				return stats, nil
			},
		},
	}

	got, err := ResolveWindowPerDeviceForTypes(store, []int{1}, []string{"cpu-load", "ram-usage"}, -1, from, to)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(askedTypes) != 2 {
		t.Errorf("expected one batched read for both types, got %v", askedTypes)
	}
	if got["cpu-load"][1]["load1"].Count != 1 {
		t.Errorf("cpu-load accumulator missing, got %+v", got["cpu-load"])
	}
	if got["ram-usage"][1]["load1"].Count != 1 {
		t.Errorf("ram-usage accumulator missing, got %+v", got["ram-usage"])
	}
}
