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
	"controller/internal/types"
)

func dashboardRequest(id, granularity string, from, to time.Time) (*httptest.ResponseRecorder, *http.Request) {
	reqURL := fmt.Sprintf("/api/stats_group/%s/dashboard?granularity=%s&from=%s&to=%s",
		id, granularity, url.QueryEscape(from.Format(time.RFC3339)), url.QueryEscape(to.Format(time.RFC3339)))
	req := httptest.NewRequest(http.MethodGet, reqURL, nil)
	req.SetPathValue("id", id)
	return httptest.NewRecorder(), req
}

func TestHandleGetDashboardBatchesSeriesIntoOneRead(t *testing.T) {
	to := time.Now().Add(-48 * time.Hour).Truncate(time.Hour)
	from := to.Add(-2 * time.Hour)
	bucket := from

	var askedTypes []string
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc:           func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
			ListDescendantGroupIDsFunc: func(id int) ([]int, error) { return []int{id}, nil },
		},
		Device: &db.TestMockDeviceStore{
			ListDevicesByGroupsFunc: func([]int) ([]types.Device, error) { return []types.Device{{ID: 1, Name: "alpha"}}, nil },
		},
		StatRollup: &db.TestMockStatRollupStore{
			GetRollupsForDevicesInRangeForTypesFunc: func(deviceIDs []int, monitorTypes []string, granularity string, gotFrom, gotTo time.Time) ([]types.StatRollup, error) {
				askedTypes = monitorTypes
				var rows []types.StatRollup
				for _, mt := range monitorTypes {
					rows = append(rows, types.StatRollup{
						DeviceID: 1, MonitorType: mt, Granularity: granularity,
						BucketStart: bucket, ValueJSON: `{"load1":{"sum":1,"count":1,"min":1,"max":1}}`,
					})
				}
				return rows, nil
			},
		},
		Stat: &db.TestMockStatStore{
			GetStatsInRangeForDevicesForTypesFunc: func(deviceIDs []int, monitorTypes []string, gotFrom, gotTo time.Time) ([]types.Stat, error) {
				t.Fatalf("expected no raw-data read for a fully-historical range")
				return nil, nil
			},
			GetLastStatsForDevicesForTypesFunc: func(deviceIDs []int, monitorTypes []string) ([]types.Stat, error) {
				return []types.Stat{}, nil
			},
		},
		WifiSSIDStat: &db.TestMockWifiSSIDStatStore{
			GetWifiSSIDStatsForDevicesInRangeFunc: func(deviceIDs []int, granularity string, gotFrom, gotTo time.Time) ([]types.WifiSSIDStat, error) {
				return []types.WifiSSIDStat{}, nil
			},
		},
	}

	rec, req := dashboardRequest("1", "1h", from, to)
	HandleGetDashboard(store)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	if len(askedTypes) != len(dashboardStatTasks) {
		t.Errorf("expected one batched read for all %d dashboard tasks, got %v", len(dashboardStatTasks), askedTypes)
	}

	var resp struct {
		Series map[string]struct {
			Points []struct {
				BucketStart time.Time `json:"bucket_start"`
				Partial     bool      `json:"partial"`
			} `json:"points"`
		} `json:"series"`
		Devices []groupDeviceRow `json:"devices"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	for _, task := range dashboardStatTasks {
		series, ok := resp.Series[task]
		if !ok {
			t.Errorf("missing series for %q", task)
			continue
		}
		if len(series.Points) != 1 || series.Points[0].Partial {
			t.Errorf("expected one closed point for %q, got %+v", task, series.Points)
		}
	}
	if len(resp.Devices) != 1 || resp.Devices[0].Name != "alpha" {
		t.Errorf("expected the device overview, got %+v", resp.Devices)
	}
}

func TestHandleGetDashboardRejectsBadInput(t *testing.T) {
	rec, req := dashboardRequest("abc", "1h", time.Now().Add(-time.Hour), time.Now())
	HandleGetDashboard(&db.DataStore{})(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}
