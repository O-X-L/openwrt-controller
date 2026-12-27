package wifistats

import (
	"strconv"
	"testing"
	"time"

	"controller/internal/db"
	"controller/internal/monitor"
	"controller/internal/statrollup"
	"controller/internal/types"
)

func TestAddFieldAccumulatesSumCountMinMax(t *testing.T) {
	var a monitor.FieldAcc
	addField(&a, 4)
	addField(&a, 6)
	addField(&a, 5)
	if a.Sum != 15 || a.Count != 3 || a.Min != 4 || a.Max != 6 {
		t.Errorf("expected sum 15/count 3/min 4/max 6, got %+v", a)
	}
}

func TestComputeRawBucketGroupsByDeviceSSIDBand(t *testing.T) {
	now := time.Now().UTC()
	sample2 := now.Add(30 * time.Second)
	store := &db.DataStore{WifiClient: &db.TestMockWifiClientStore{
		GetWifiClientsInRangeFunc: func(from, to time.Time) ([]types.WifiClient, error) {
			return []types.WifiClient{
				// device 1, "Office" 2g: 2 clients in one sample
				{DeviceID: 1, SSID: "Office", Band: "2g", MAC: "aa", Signal: -60, RecordedAt: now},
				{DeviceID: 1, SSID: "Office", Band: "2g", MAC: "bb", Signal: -70, RecordedAt: now},
				// device 1, "Guest" 5g: 1 client in a second sample (later)
				{DeviceID: 1, SSID: "Guest", Band: "5g", MAC: "cc", Signal: -80, RecordedAt: sample2},
				// device 2, "Office" 2g: 1 client
				{DeviceID: 2, SSID: "Office", Band: "2g", MAC: "dd", Signal: -50, RecordedAt: now},
			}, nil
		},
	}}

	rows, err := computeRawBucket(store, now, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// 3 per-SSID buckets + 2 per-device total buckets (reserved empty SSID/band).
	if len(rows) != 5 {
		t.Fatalf("expected 3 (device,ssid,band) + 2 total buckets, got %d: %+v", len(rows), rows)
	}

	by := map[[3]string]map[string]monitor.FieldAcc{}
	for _, r := range rows {
		acc, err := monitor.ParseFieldAccs(r.ValueJSON)
		if err != nil {
			t.Fatalf("bad value_json: %v", err)
		}
		by[[3]string{r.SSID, r.Band, strconv.Itoa(r.DeviceID)}] = acc
	}

	office := by[[3]string{"Office", "2g", "1"}]
	// count: one sample of 2 clients -> avg 2, max 2, one sample counted
	if office["count"].Sum != 2 || office["count"].Count != 1 || office["count"].Max != 2 {
		t.Errorf("Office/2g count should be one sample of 2, got %+v", office["count"])
	}
	// signal: two clients (-60, -70)
	if office["signal"].Sum != -130 || office["signal"].Count != 2 || office["signal"].Min != -70 || office["signal"].Max != -60 {
		t.Errorf("Office/2g signal should be sum -130/count 2, got %+v", office["signal"])
	}

	guest := by[[3]string{"Guest", "5g", "1"}]
	if guest["count"].Sum != 1 || guest["count"].Count != 1 {
		t.Errorf("Guest/5g count should be one sample of 1, got %+v", guest["count"])
	}

	if _, ok := by[[3]string{"Office", "2g", "2"}]; !ok {
		t.Errorf("device 2's Office/2g bucket missing")
	}

	// Device 1's total: 2 clients in sample 1 + 1 client in sample 2 = 3 over 2 samples.
	total := by[[3]string{"", "", "1"}]
	if total["count"].Sum != 3 || total["count"].Count != 2 || total["count"].Max != 2 {
		t.Errorf("device 1 total should be 3 clients over 2 samples (peak 2), got %+v", total["count"])
	}
	// signal across all three clients (-60, -70, -80)
	if total["signal"].Count != 3 || total["signal"].Min != -80 || total["signal"].Max != -60 {
		t.Errorf("device 1 total signal should cover 3 clients, got %+v", total["signal"])
	}
}

func TestComputeRawBucketRecordsZeroClientSSIDPresence(t *testing.T) {
	now := time.Now().UTC()
	sample2 := now.Add(30 * time.Second)
	store := &db.DataStore{WifiClient: &db.TestMockWifiClientStore{
		GetWifiClientsInRangeFunc: func(from, to time.Time) ([]types.WifiClient, error) {
			return []types.WifiClient{
				// "Office" has 2 clients in sample 1, none (presence row) in sample 2.
				{DeviceID: 1, SSID: "Office", Band: "2g", MAC: "aa", Signal: -60, RecordedAt: now},
				{DeviceID: 1, SSID: "Office", Band: "2g", MAC: "bb", Signal: -70, RecordedAt: now},
				{DeviceID: 1, SSID: "Office", Band: "2g", MAC: "", Signal: 0, RecordedAt: sample2},
			}, nil
		},
	}}

	rows, err := computeRawBucket(store, now, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	by := map[[3]string]map[string]monitor.FieldAcc{}
	for _, r := range rows {
		acc, err := monitor.ParseFieldAccs(r.ValueJSON)
		if err != nil {
			t.Fatalf("bad value_json: %v", err)
		}
		by[[3]string{r.SSID, r.Band, strconv.Itoa(r.DeviceID)}] = acc
	}

	office := by[[3]string{"Office", "2g", "1"}]
	// The zero-client presence sample must be counted, so the average is over
	// both samples (2 + 0) / 2 = 1, not 2 / 1.
	if office["count"].Sum != 2 || office["count"].Count != 2 || office["count"].Min != 0 || office["count"].Max != 2 {
		t.Errorf("Office/2g count should be 2 clients over 2 samples (min 0), got %+v", office["count"])
	}
	if office["signal"].Count != 2 {
		t.Errorf("Office/2g signal should cover only the 2 real clients, got %+v", office["signal"])
	}
}

func TestComputeBucketRollupsCombinesFinerTier(t *testing.T) {
	store := &db.DataStore{WifiSSIDStat: &db.TestMockWifiSSIDStatStore{
		GetWifiSSIDStatsInRangeFunc: func(granularity string, from, to time.Time) ([]types.WifiSSIDStat, error) {
			v1, _ := monitor.MarshalFieldAccs(map[string]monitor.FieldAcc{"count": {Sum: 4, Count: 2, Min: 1, Max: 3}})
			v2, _ := monitor.MarshalFieldAccs(map[string]monitor.FieldAcc{"count": {Sum: 8, Count: 2, Min: 3, Max: 5}})
			return []types.WifiSSIDStat{
				{DeviceID: 1, SSID: "Office", Band: "2g", ValueJSON: v1},
				{DeviceID: 1, SSID: "Office", Band: "2g", ValueJSON: v2},
			}, nil
		},
	}}

	start := time.Now().UTC().Truncate(time.Hour)
	rows, err := computeBucketRollups(store, statrollup.Tiers[1], start, start.Add(time.Hour))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected one combined bucket, got %+v", rows)
	}
	acc, err := monitor.ParseFieldAccs(rows[0].ValueJSON)
	if err != nil {
		t.Fatalf("bad value_json: %v", err)
	}
	// two 5m buckets combined: sum 12, 4 samples, min 1, max 5
	if acc["count"].Sum != 12 || acc["count"].Count != 4 || acc["count"].Min != 1 || acc["count"].Max != 5 {
		t.Errorf("combined count should be sum 12/count 4/min 1/max 5, got %+v", acc["count"])
	}
}
