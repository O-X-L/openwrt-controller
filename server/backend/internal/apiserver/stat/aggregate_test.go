package stat

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"controller/internal/db"
	"controller/internal/monitor"
	"controller/internal/types"
)

func TestHandleGetAggregateUnknownTaskReturns404(t *testing.T) {
	store := &db.DataStore{}

	req := httptest.NewRequest(http.MethodGet, "/api/stats_group/1/aggregate/not-a-task", nil)
	req.SetPathValue("task", "not-a-task")
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()

	HandleGetAggregate(store)(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleGetAggregateNetworkLoadIsSupported(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc:           func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
			ListDescendantGroupIDsFunc: func(id int) ([]int, error) { return []int{id}, nil },
		},
		Device: &db.TestMockDeviceStore{
			ListDevicesByGroupsFunc: func(groupIDs []int) ([]types.Device, error) { return nil, nil },
		},
		Stat: &db.TestMockStatStore{
			GetLastStatsForDevicesFunc: func(deviceIDs []int, monitorType string) ([]types.Stat, error) { return nil, nil },
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/stats_group/1/aggregate/network-load", nil)
	req.SetPathValue("task", monitor.TypeNetworkLoad)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()

	HandleGetAggregate(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for the network-load gauge, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleGetAggregateUnknownGroupReturns404(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{}, db.ErrNotFound },
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/stats_group/99/aggregate/cpu-load", nil)
	req.SetPathValue("task", monitor.TypeCPULoad)
	req.SetPathValue("id", "99")
	rec := httptest.NewRecorder()

	HandleGetAggregate(store)(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleGetAggregateEmptyGroupReturnsZeroDeviceCount(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc:           func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
			ListDescendantGroupIDsFunc: func(id int) ([]int, error) { return []int{id}, nil },
		},
		Device: &db.TestMockDeviceStore{
			ListDevicesByGroupsFunc: func(groupIDs []int) ([]types.Device, error) { return nil, nil },
		},
		Stat: &db.TestMockStatStore{
			GetLastStatsForDevicesFunc: func(deviceIDs []int, monitorType string) ([]types.Stat, error) { return nil, nil },
		},
	}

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
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.DeviceCount != 0 || len(resp.Fields) != 0 {
		t.Errorf("expected an empty result, got %+v", resp)
	}
}

func TestHandleGetAggregateComputesAcrossDevices(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc:           func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
			ListDescendantGroupIDsFunc: func(id int) ([]int, error) { return []int{id, id + 1}, nil },
		},
		Device: &db.TestMockDeviceStore{
			ListDevicesByGroupsFunc: func(groupIDs []int) ([]types.Device, error) {
				return []types.Device{{ID: 1}, {ID: 2}}, nil
			},
		},
		Stat: &db.TestMockStatStore{
			GetLastStatsForDevicesFunc: func(deviceIDs []int, monitorType string) ([]types.Stat, error) {
				return []types.Stat{
					{DeviceID: 1, ValueJSON: `{"load1":0.1}`},
					{DeviceID: 2, ValueJSON: `{"load1":0.3}`},
				}, nil
			},
		},
	}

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
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.DeviceCount != 2 {
		t.Errorf("expected device_count 2, got %d", resp.DeviceCount)
	}
	load1 := resp.Fields["load1"]
	if load1.Count != 2 || load1.Min != 0.1 || load1.Max != 0.3 || load1.Avg < 0.199 || load1.Avg > 0.201 {
		t.Errorf("unexpected load1 aggregate: %+v", load1)
	}
}
