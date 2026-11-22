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

func deviceTimeseriesRequest(task, id, query string) (*httptest.ResponseRecorder, *http.Request) {
	req := httptest.NewRequest(http.MethodGet, "/api/stats_device/"+id+"/timeseries/"+task+"?"+query, nil)
	req.SetPathValue("task", task)
	req.SetPathValue("id", id)
	return httptest.NewRecorder(), req
}

func TestHandleGetDeviceTimeseriesRejectsBadInput(t *testing.T) {
	for name, tc := range map[string]struct {
		task, id, query string
		want            int
	}{
		"unknown task":        {"not-a-task", "1", "granularity=1h", http.StatusNotFound},
		"invalid device id":   {monitor.TypeCPULoad, "abc", "granularity=1h", http.StatusBadRequest},
		"invalid granularity": {monitor.TypeCPULoad, "1", "granularity=3m", http.StatusBadRequest},
		"missing granularity": {monitor.TypeCPULoad, "1", "", http.StatusBadRequest},
		"invalid from":        {monitor.TypeCPULoad, "1", "granularity=1h&from=yesterday", http.StatusBadRequest},
		"from after to":       {monitor.TypeCPULoad, "1", "granularity=1h&from=2026-02-01T00:00:00Z&to=2026-01-01T00:00:00Z", http.StatusBadRequest},
		"range too large":     {monitor.TypeCPULoad, "1", "granularity=5m&from=2026-01-01T00:00:00Z&to=2026-03-01T00:00:00Z", http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			rec, req := deviceTimeseriesRequest(tc.task, tc.id, tc.query)
			HandleGetDeviceTimeseries(&db.DataStore{})(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("expected %d, got %d: %s", tc.want, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestHandleGetDeviceTimeseriesUnknownDeviceReturns404(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		GetDeviceByIDFunc: func(int) (types.Device, error) { return types.Device{}, db.ErrNotFound },
	}}
	rec, req := deviceTimeseriesRequest(monitor.TypeCPULoad, "99", "granularity=1h")
	HandleGetDeviceTimeseries(store)(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleGetDeviceTimeseriesReadsOnlyThatDevice(t *testing.T) {
	to := time.Now().Add(-48 * time.Hour).Truncate(time.Hour)
	from := to.Add(-2 * time.Hour)

	var askedFor []int
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(id int) (types.Device, error) { return types.Device{ID: id}, nil },
		},
		StatRollup: &db.TestMockStatRollupStore{
			GetRollupsForDevicesInRangeFunc: func(deviceIDs []int, monitorType, granularity string, _, _ time.Time) ([]types.StatRollup, error) {
				askedFor = deviceIDs
				return []types.StatRollup{
					{DeviceID: 7, BucketStart: from, ValueJSON: `{"load1":{"sum":3,"count":2,"min":1,"max":2}}`},
					{DeviceID: 7, BucketStart: from.Add(time.Hour), ValueJSON: `{"load1":{"sum":4,"count":2,"min":2,"max":2}}`},
				}, nil
			},
		},
	}

	query := fmt.Sprintf("granularity=1h&from=%s&to=%s", url.QueryEscape(from.Format(time.RFC3339)), url.QueryEscape(to.Format(time.RFC3339)))
	rec, req := deviceTimeseriesRequest(monitor.TypeCPULoad, "7", query)
	HandleGetDeviceTimeseries(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if len(askedFor) != 1 || askedFor[0] != 7 {
		t.Errorf("the rollups of exactly device 7 must be read, got %v", askedFor)
	}

	var resp deviceTimeseriesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.DeviceID != 7 || resp.MonitorType != monitor.TypeCPULoad || resp.Granularity != "1h" {
		t.Errorf("unexpected response header: %+v", resp)
	}
	if len(resp.Points) != 2 || resp.Points[0].Partial || !resp.Points[0].BucketStart.Equal(from) {
		t.Fatalf("expected 2 closed points in ascending order, got %+v", resp.Points)
	}
	if got := resp.Points[0].Fields["load1"]; got.Avg != 1.5 || got.Min != 1 || got.Max != 2 || got.Count != 2 {
		t.Errorf("expected load1 avg 1.5 / min 1 / max 2 over 2 samples, got %+v", got)
	}
}

func TestHandleGetDeviceTimeseriesReachingNowAppendsPartialPoint(t *testing.T) {
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(id int) (types.Device, error) { return types.Device{ID: id}, nil },
		},
		StatRollup: &db.TestMockStatRollupStore{
			GetRollupsForDevicesInRangeFunc: func([]int, string, string, time.Time, time.Time) ([]types.StatRollup, error) {
				return nil, nil
			},
		},
		Stat: &db.TestMockStatStore{
			GetStatsInRangeForDevicesFunc: func(deviceIDs []int, _ string, _, _ time.Time) ([]types.Stat, error) {
				if len(deviceIDs) != 1 || deviceIDs[0] != 7 {
					t.Errorf("the open bucket must be built from device 7's raw stats only, got %v", deviceIDs)
				}
				return []types.Stat{{DeviceID: 7, MonitorType: monitor.TypeCPULoad, ValueJSON: `{"load1":0.5}`, RecordedAt: time.Now().UTC()}}, nil
			},
		},
	}

	rec, req := deviceTimeseriesRequest(monitor.TypeCPULoad, "7", "granularity=1h")
	HandleGetDeviceTimeseries(store)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp deviceTimeseriesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if n := len(resp.Points); n != 1 || !resp.Points[0].Partial {
		t.Fatalf("expected exactly one partial point for the still-open bucket, got %+v", resp.Points)
	}
}

func TestHandleGetDeviceTimeseriesStoreFailureReturns500(t *testing.T) {
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(id int) (types.Device, error) { return types.Device{ID: id}, nil },
		},
		StatRollup: &db.TestMockStatRollupStore{
			GetRollupsForDevicesInRangeFunc: func([]int, string, string, time.Time, time.Time) ([]types.StatRollup, error) {
				return nil, fmt.Errorf("boom")
			},
		},
	}
	to := time.Now().Add(-48 * time.Hour).Truncate(time.Hour)
	query := fmt.Sprintf("granularity=1h&from=%s&to=%s", url.QueryEscape(to.Add(-time.Hour).Format(time.RFC3339)), url.QueryEscape(to.Format(time.RFC3339)))
	rec, req := deviceTimeseriesRequest(monitor.TypeCPULoad, "7", query)
	HandleGetDeviceTimeseries(store)(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
}
