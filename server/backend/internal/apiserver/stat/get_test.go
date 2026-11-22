package stat

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"controller/internal/db"
	"controller/internal/monitor"
	"controller/internal/types"
)

func storeWithDeviceAndStats(deviceID int, stats []types.Stat) *db.DataStore {
	return &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(id int) (types.Device, error) {
				if id != deviceID {
					return types.Device{}, db.ErrNotFound
				}
				return types.Device{ID: id}, nil
			},
		},
		Stat: &db.TestMockStatStore{
			GetLastStatsFunc: func(id int, monitorType string, limit int) ([]types.Stat, error) {
				if id != deviceID || monitorType != monitor.TypeCPULoad {
					return nil, nil
				}
				if limit < len(stats) {
					return stats[:limit], nil
				}
				return stats, nil
			},
		},
	}
}

func TestHandleGetLastReturnsStats(t *testing.T) {
	stats := []types.Stat{
		{ID: 2, DeviceID: 1, MonitorType: monitor.TypeCPULoad, ValueJSON: `{"load1":0.2}`},
		{ID: 1, DeviceID: 1, MonitorType: monitor.TypeCPULoad, ValueJSON: `{"load1":0.1}`},
	}
	store := storeWithDeviceAndStats(1, stats)

	req := httptest.NewRequest(http.MethodGet, "/api/stats_device/1/last/cpu-load", nil)
	req.SetPathValue("task", monitor.TypeCPULoad)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()

	HandleGetLast(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `load1\":0.2`) || !strings.Contains(rec.Body.String(), `load1\":0.1`) {
		t.Errorf("expected both stat values in response, got %s", rec.Body.String())
	}
}

func TestHandleGetLastUnknownTaskReturns404(t *testing.T) {
	store := storeWithDeviceAndStats(1, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/stats_device/1/last/not-a-task", nil)
	req.SetPathValue("task", "not-a-task")
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()

	HandleGetLast(store)(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleGetLastUnknownDeviceReturns404(t *testing.T) {
	store := storeWithDeviceAndStats(1, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/stats_device/99/last/cpu-load", nil)
	req.SetPathValue("task", monitor.TypeCPULoad)
	req.SetPathValue("id", "99")
	rec := httptest.NewRecorder()

	HandleGetLast(store)(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleGetLastInvalidDeviceIDReturns400(t *testing.T) {
	store := storeWithDeviceAndStats(1, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/stats_device/abc/last/cpu-load", nil)
	req.SetPathValue("task", monitor.TypeCPULoad)
	req.SetPathValue("id", "abc")
	rec := httptest.NewRecorder()

	HandleGetLast(store)(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleGetLastRespectsNParam(t *testing.T) {
	stats := []types.Stat{
		{ID: 3, DeviceID: 1, MonitorType: monitor.TypeCPULoad, ValueJSON: `{"load1":0.3}`},
		{ID: 2, DeviceID: 1, MonitorType: monitor.TypeCPULoad, ValueJSON: `{"load1":0.2}`},
		{ID: 1, DeviceID: 1, MonitorType: monitor.TypeCPULoad, ValueJSON: `{"load1":0.1}`},
	}
	var gotLimit int
	store := storeWithDeviceAndStats(1, stats)
	store.Stat = &db.TestMockStatStore{
		GetLastStatsFunc: func(id int, monitorType string, limit int) ([]types.Stat, error) {
			gotLimit = limit
			return stats[:limit], nil
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/stats_device/1/last/cpu-load?n=1", nil)
	req.SetPathValue("task", monitor.TypeCPULoad)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()

	HandleGetLast(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if gotLimit != 1 {
		t.Errorf("expected limit 1, got %d", gotLimit)
	}
}

func TestHandleGetLastInvalidNReturns400(t *testing.T) {
	store := storeWithDeviceAndStats(1, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/stats_device/1/last/cpu-load?n=-1", nil)
	req.SetPathValue("task", monitor.TypeCPULoad)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()

	HandleGetLast(store)(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}
