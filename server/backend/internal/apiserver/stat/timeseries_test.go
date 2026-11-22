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

func TestHandleGetTimeseriesUnknownTaskReturns404(t *testing.T) {
	store := &db.DataStore{}

	req := httptest.NewRequest(http.MethodGet, "/api/stats_group/1/timeseries/not-a-task?granularity=1h", nil)
	req.SetPathValue("task", "not-a-task")
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()

	HandleGetTimeseries(store)(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleGetTimeseriesInvalidGranularityReturns400(t *testing.T) {
	store := &db.DataStore{}

	req := httptest.NewRequest(http.MethodGet, "/api/stats_group/1/timeseries/cpu-load?granularity=3m", nil)
	req.SetPathValue("task", monitor.TypeCPULoad)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()

	HandleGetTimeseries(store)(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleGetTimeseriesUnknownGroupReturns404(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{}, db.ErrNotFound },
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/stats_group/99/timeseries/cpu-load?granularity=1h", nil)
	req.SetPathValue("task", monitor.TypeCPULoad)
	req.SetPathValue("id", "99")
	rec := httptest.NewRecorder()

	HandleGetTimeseries(store)(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

// TestHandleGetTimeseriesFullyHistoricalRangeReturnsClosedPointsOnly
// requests a range safely in the past - every bucket should come from the
// requested tier's rollups directly, with no trailing "partial" point.
func TestHandleGetTimeseriesFullyHistoricalRangeReturnsClosedPointsOnly(t *testing.T) {
	to := time.Now().Add(-48 * time.Hour).Truncate(time.Hour)
	from := to.Add(-2 * time.Hour)
	bucket1 := from
	bucket2 := from.Add(time.Hour)

	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc:           func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
			ListDescendantGroupIDsFunc: func(id int) ([]int, error) { return []int{id}, nil },
		},
		Device: &db.TestMockDeviceStore{
			ListDevicesByGroupsFunc: func(groupIDs []int) ([]types.Device, error) { return []types.Device{{ID: 1}}, nil },
		},
		StatRollup: &db.TestMockStatRollupStore{
			GetRollupsForDevicesInRangeFunc: func(deviceIDs []int, monitorType, granularity string, gotFrom, gotTo time.Time) ([]types.StatRollup, error) {
				if granularity != "1h" {
					return nil, nil
				}
				return []types.StatRollup{
					{DeviceID: 1, BucketStart: bucket1, ValueJSON: `{"load1":{"sum":1,"count":1,"min":1,"max":1}}`},
					{DeviceID: 1, BucketStart: bucket2, ValueJSON: `{"load1":{"sum":2,"count":1,"min":2,"max":2}}`},
				}, nil
			},
		},
		Stat: &db.TestMockStatStore{
			GetStatsInRangeForDevicesFunc: func(deviceIDs []int, monitorType string, gotFrom, gotTo time.Time) ([]types.Stat, error) {
				t.Fatalf("expected no raw-data read for a fully-historical range")
				return nil, nil
			},
		},
	}

	// url.QueryEscape matters here, not just cosmetic: an RFC3339 timestamp
	// outside UTC ("...+02:00") contains a literal "+", which
	// url.ParseQuery would otherwise decode as a space (the
	// application/x-www-form-urlencoded convention), corrupting the
	// timestamp before it ever reaches time.Parse.
	reqURL := fmt.Sprintf("/api/stats_group/1/timeseries/cpu-load?granularity=1h&from=%s&to=%s",
		url.QueryEscape(from.Format(time.RFC3339)), url.QueryEscape(to.Format(time.RFC3339)))
	req := httptest.NewRequest(http.MethodGet, reqURL, nil)
	req.SetPathValue("task", monitor.TypeCPULoad)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()

	HandleGetTimeseries(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp statTimeseriesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if len(resp.Points) != 2 {
		t.Fatalf("expected 2 closed points, got %d: %+v", len(resp.Points), resp.Points)
	}
	if resp.Points[0].Partial || resp.Points[1].Partial {
		t.Errorf("expected no partial points for a fully-historical range, got %+v", resp.Points)
	}
	if !resp.Points[0].BucketStart.Equal(bucket1) || !resp.Points[1].BucketStart.Equal(bucket2) {
		t.Errorf("expected ascending bucket order %v then %v, got %+v", bucket1, bucket2, resp.Points)
	}
}

// TestHandleGetTimeseriesReachingNowAppendsPartialPoint requests a range
// ending at "now" - the tail-fill should append exactly one extra point,
// marked partial, reflecting whatever raw data exists in the still-open
// bucket.
func TestHandleGetTimeseriesReachingNowAppendsPartialPoint(t *testing.T) {
	to := time.Now()
	from := to.Add(-2 * time.Hour)

	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc:           func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
			ListDescendantGroupIDsFunc: func(id int) ([]int, error) { return []int{id}, nil },
		},
		Device: &db.TestMockDeviceStore{
			ListDevicesByGroupsFunc: func(groupIDs []int) ([]types.Device, error) { return []types.Device{{ID: 1}}, nil },
		},
		StatRollup: &db.TestMockStatRollupStore{
			GetRollupsForDevicesInRangeFunc: func(deviceIDs []int, monitorType, granularity string, gotFrom, gotTo time.Time) ([]types.StatRollup, error) {
				return nil, nil // no closed rollups anywhere in this test
			},
		},
		Stat: &db.TestMockStatStore{
			GetStatsInRangeForDevicesFunc: func(deviceIDs []int, monitorType string, gotFrom, gotTo time.Time) ([]types.Stat, error) {
				return []types.Stat{{DeviceID: 1, ValueJSON: `{"load1":0.7}`}}, nil
			},
		},
	}

	// url.QueryEscape matters here, not just cosmetic: an RFC3339 timestamp
	// outside UTC ("...+02:00") contains a literal "+", which
	// url.ParseQuery would otherwise decode as a space (the
	// application/x-www-form-urlencoded convention), corrupting the
	// timestamp before it ever reaches time.Parse.
	reqURL := fmt.Sprintf("/api/stats_group/1/timeseries/cpu-load?granularity=1h&from=%s&to=%s",
		url.QueryEscape(from.Format(time.RFC3339)), url.QueryEscape(to.Format(time.RFC3339)))
	req := httptest.NewRequest(http.MethodGet, reqURL, nil)
	req.SetPathValue("task", monitor.TypeCPULoad)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()

	HandleGetTimeseries(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp statTimeseriesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if len(resp.Points) != 1 {
		t.Fatalf("expected exactly 1 (partial) point, got %d: %+v", len(resp.Points), resp.Points)
	}
	if !resp.Points[0].Partial {
		t.Errorf("expected the point to be marked partial, got %+v", resp.Points[0])
	}
	if resp.Points[0].Fields["load1"].Count != 1 || resp.Points[0].Fields["load1"].Avg != 0.7 {
		t.Errorf("expected the raw fallback value to be reflected, got %+v", resp.Points[0].Fields["load1"])
	}
}

func TestHandleGetTimeseriesInvalidRangeReturns400(t *testing.T) {
	store := &db.DataStore{}

	req := httptest.NewRequest(http.MethodGet, "/api/stats_group/1/timeseries/cpu-load?granularity=1h&from=2026-01-02T00:00:00Z&to=2026-01-01T00:00:00Z", nil)
	req.SetPathValue("task", monitor.TypeCPULoad)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()

	HandleGetTimeseries(store)(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for from >= to, got %d: %s", rec.Code, rec.Body.String())
	}
}
