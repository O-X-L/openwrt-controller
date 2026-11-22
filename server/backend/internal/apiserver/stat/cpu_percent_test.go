package stat

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"controller/internal/db"
	"controller/internal/monitor"
	"controller/internal/types"
)

// Two devices in a group: 1 has 2 cores, 2 has 4, 3 has not reported its core
// count yet. All of them sit at a load of 2.0.
func groupWithMixedCores(rollups []types.StatRollup, raw []types.Stat) *db.DataStore {
	devices := []types.Device{{ID: 1, CPUCores: 2}, {ID: 2, CPUCores: 4}, {ID: 3}}
	return &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc:           func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
			ListDescendantGroupIDsFunc: func(id int) ([]int, error) { return []int{id}, nil },
		},
		Device: &db.TestMockDeviceStore{
			ListDevicesByGroupsFunc: func([]int) ([]types.Device, error) { return devices, nil },
		},
		StatRollup: &db.TestMockStatRollupStore{
			GetRollupsForDevicesInRangeFunc: func([]int, string, string, time.Time, time.Time) ([]types.StatRollup, error) {
				return rollups, nil
			},
		},
		Stat: &db.TestMockStatStore{
			GetStatsInRangeForDevicesFunc: func(ids []int, monitorType string, _, _ time.Time) ([]types.Stat, error) {
				wanted := map[int]bool{}
				for _, id := range ids {
					wanted[id] = true
				}
				var out []types.Stat
				for _, s := range raw {
					if wanted[s.DeviceID] && s.MonitorType == monitorType {
						out = append(out, s)
					}
				}
				return out, nil
			},
			GetLastStatsForDevicesFunc: func(ids []int, monitorType string) ([]types.Stat, error) {
				return raw, nil
			},
		},
	}
}

const load2 = `{"load1":2,"load5":2,"load15":2}`

func cpuRaw(deviceID int) types.Stat {
	return types.Stat{DeviceID: deviceID, MonitorType: monitor.TypeCPULoad, ValueJSON: load2, RecordedAt: time.Now().UTC()}
}

type groupSeries struct {
	Points []struct {
		Partial bool `json:"partial"`
		Fields  map[string]struct {
			Avg   float64 `json:"avg"`
			Min   float64 `json:"min"`
			Max   float64 `json:"max"`
			Count int     `json:"count"`
		} `json:"fields"`
	} `json:"points"`
}

func getGroupSeries(t *testing.T, store *db.DataStore, task, query string) groupSeries {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/stats_group/1/timeseries/"+task+"?"+query, nil)
	req.SetPathValue("task", task)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	HandleGetTimeseries(store)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var out groupSeries
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("failed to decode: %v", err)
	}
	return out
}

func historicalQuery() (string, time.Time) {
	to := time.Now().Add(-48 * time.Hour).Truncate(time.Hour)
	from := to.Add(-time.Hour)
	return fmt.Sprintf("granularity=1h&from=%s&to=%s", url.QueryEscape(from.Format(time.RFC3339)), url.QueryEscape(to.Format(time.RFC3339))), from
}

func TestGroupTimeseriesAveragesCPULoadAsPercentOfEachDevicesCapacity(t *testing.T) {
	query, bucket := historicalQuery()
	rollup := func(id int) types.StatRollup {
		return types.StatRollup{DeviceID: id, BucketStart: bucket,
			ValueJSON: `{"load1":{"sum":2,"count":1,"min":2,"max":2},"load5":{"sum":2,"count":1,"min":2,"max":2},"load15":{"sum":2,"count":1,"min":2,"max":2}}`}
	}
	store := groupWithMixedCores([]types.StatRollup{rollup(1), rollup(2), rollup(3)}, nil)

	series := getGroupSeries(t, store, monitor.TypeCPULoad, query)
	if len(series.Points) != 1 {
		t.Fatalf("expected one closed point, got %+v", series.Points)
	}
	f := series.Points[0].Fields

	// a load of 2.0 is 100% of a 2-core device and 50% of a 4-core one
	if p := f["load1_percent"]; p.Avg != 75 || p.Min != 50 || p.Max != 100 || p.Count != 2 {
		t.Errorf("load1_percent over the two devices with a known core count: avg 75 / min 50 / max 100 / count 2, got %+v", p)
	}
	if p := f["load5_percent"]; p.Avg != 75 {
		t.Errorf("load5_percent: expected avg 75, got %+v", p)
	}
	if p := f["load15_percent"]; p.Avg != 75 {
		t.Errorf("load15_percent: expected avg 75, got %+v", p)
	}
	// the raw load averages are unchanged and still cover every device
	if p := f["load1"]; p.Avg != 2 || p.Count != 3 {
		t.Errorf("raw load1 must stay as it was (avg 2 over 3 devices), got %+v", p)
	}
}

func TestGroupTimeseriesHasNoPercentWhenNoDeviceReportedItsCores(t *testing.T) {
	query, bucket := historicalQuery()
	store := groupWithMixedCores([]types.StatRollup{
		{DeviceID: 3, BucketStart: bucket, ValueJSON: `{"load1":{"sum":2,"count":1,"min":2,"max":2}}`},
	}, nil)
	f := getGroupSeries(t, store, monitor.TypeCPULoad, query).Points[0].Fields
	if _, ok := f["load1_percent"]; ok {
		t.Errorf("a percentage needs a core count: %+v", f)
	}
	if f["load1"].Avg != 2 {
		t.Errorf("the raw load is still there, got %+v", f)
	}
}

func TestGroupTimeseriesPartialBucketAlsoGetsCPUPercent(t *testing.T) {
	store := groupWithMixedCores(nil, []types.Stat{cpuRaw(1), cpuRaw(2), cpuRaw(3)})
	series := getGroupSeries(t, store, monitor.TypeCPULoad, "granularity=1h")
	if len(series.Points) != 1 || !series.Points[0].Partial {
		t.Fatalf("expected exactly the open bucket as a partial point, got %+v", series.Points)
	}
	f := series.Points[0].Fields
	if p := f["load1_percent"]; p.Avg != 75 || p.Count != 2 || p.Min != 50 || p.Max != 100 {
		t.Errorf("the open bucket's percent must be built per device as well: avg 75 / count 2, got %+v", p)
	}
	if p := f["load1"]; p.Count != 3 || p.Avg != 2 {
		t.Errorf("raw load over all 3 devices expected, got %+v", p)
	}
}

func TestGroupTimeseriesLeavesOtherTasksAlone(t *testing.T) {
	query, bucket := historicalQuery()
	store := groupWithMixedCores([]types.StatRollup{
		{DeviceID: 1, BucketStart: bucket, ValueJSON: `{"used_percent":{"sum":40,"count":1,"min":40,"max":40}}`},
	}, nil)
	f := getGroupSeries(t, store, monitor.TypeRAMUsage, query).Points[0].Fields
	if len(f) != 1 || f["used_percent"].Avg != 40 {
		t.Errorf("only cpu-load gets derived fields, got %+v", f)
	}
}

func TestDeviceTimeseriesGetsCPUPercentForItsOwnCores(t *testing.T) {
	query, bucket := historicalQuery()
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(id int) (types.Device, error) { return types.Device{ID: id, CPUCores: 4}, nil },
		},
		StatRollup: &db.TestMockStatRollupStore{
			GetRollupsForDevicesInRangeFunc: func([]int, string, string, time.Time, time.Time) ([]types.StatRollup, error) {
				return []types.StatRollup{{DeviceID: 7, BucketStart: bucket, ValueJSON: `{"load1":{"sum":2,"count":1,"min":2,"max":2}}`}}, nil
			},
		},
	}
	rec, req := deviceTimeseriesRequest(monitor.TypeCPULoad, "7", query)
	HandleGetDeviceTimeseries(store)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp deviceTimeseriesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if p := resp.Points[0].Fields["load1_percent"]; p.Avg != 50 {
		t.Errorf("a load of 2.0 on 4 cores is 50%%, got %+v", p)
	}
}

func TestGroupAggregateAddsCPUPercentPerDevice(t *testing.T) {
	store := groupWithMixedCores(nil, []types.Stat{cpuRaw(1), cpuRaw(2), cpuRaw(3)})
	req := httptest.NewRequest(http.MethodGet, "/api/stats_group/1/aggregate/cpu-load", nil)
	req.SetPathValue("task", monitor.TypeCPULoad)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	HandleGetAggregate(store)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp statAggregateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if p := resp.Fields["load1_percent"]; p.Avg != 75 || p.Min != 50 || p.Max != 100 || p.Count != 2 {
		t.Errorf("live aggregate: percent avg 75 / min 50 / max 100 over the 2 devices with cores, got %+v", p)
	}
	if p := resp.Fields["load1"]; p.Avg != 2 || p.Count != 3 {
		t.Errorf("raw load1 must cover all 3 devices, got %+v", p)
	}
	if resp.DeviceCount != 3 {
		t.Errorf("expected device_count 3, got %d", resp.DeviceCount)
	}
}
