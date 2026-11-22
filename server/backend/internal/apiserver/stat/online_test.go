package stat

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"controller/internal/db"
	"controller/internal/types"
)

func TestHandleGetOnlineHistoryReturnsCurrentStateAndTransitions(t *testing.T) {
	lastChange := time.Now().Add(-time.Minute).Truncate(time.Second)
	wentOffline := time.Now().Add(-time.Hour).Truncate(time.Second)
	cameBack := time.Now().Add(-50 * time.Minute).Truncate(time.Second)

	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(id int) (types.Device, error) {
				if id != 1 {
					return types.Device{}, db.ErrNotFound
				}
				return types.Device{ID: 1, Online: true, LastOnlineChangeAt: &lastChange}, nil
			},
		},
		OnlineTransition: &db.TestMockOnlineTransitionStore{
			ListOnlineTransitionsFunc: func(deviceID int, from, to time.Time) ([]types.OnlineTransition, error) {
				if deviceID != 1 {
					t.Fatalf("unexpected device id: %d", deviceID)
				}
				return []types.OnlineTransition{{DeviceID: 1, WentOfflineAt: wentOffline, CameBackOnlineAt: &cameBack}}, nil
			},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/stats_device/1/timeseries/online", nil)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()

	HandleGetOnlineHistory(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"online":true`) {
		t.Errorf("expected current online state in response, got %s", body)
	}
	if !strings.Contains(body, `"went_offline_at"`) || !strings.Contains(body, `"came_back_online_at"`) {
		t.Errorf("expected the transition period in response, got %s", body)
	}
}

func TestHandleGetOnlineHistoryDeviceNotFound(t *testing.T) {
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(id int) (types.Device, error) {
				return types.Device{}, db.ErrNotFound
			},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/stats_device/99/timeseries/online", nil)
	req.SetPathValue("id", "99")
	rec := httptest.NewRecorder()

	HandleGetOnlineHistory(store)(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleGetOnlineHistoryInvalidDeviceID(t *testing.T) {
	store := &db.DataStore{}

	req := httptest.NewRequest(http.MethodGet, "/api/stats_device/abc/timeseries/online", nil)
	req.SetPathValue("id", "abc")
	rec := httptest.NewRecorder()

	HandleGetOnlineHistory(store)(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleGetOnlineHistoryInvalidFromTo(t *testing.T) {
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(id int) (types.Device, error) {
				return types.Device{ID: 1}, nil
			},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/stats_device/1/timeseries/online?from=not-a-time", nil)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()

	HandleGetOnlineHistory(store)(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid from, got %d", rec.Code)
	}
}

func TestHandleGetOnlineHistoryFromAfterToIsRejected(t *testing.T) {
	store := &db.DataStore{
		Device: &db.TestMockDeviceStore{
			GetDeviceByIDFunc: func(id int) (types.Device, error) {
				return types.Device{ID: 1}, nil
			},
		},
	}

	now := time.Now().UTC()
	req := httptest.NewRequest(http.MethodGet, "/api/stats_device/1/timeseries/online?from="+now.Format(time.RFC3339)+"&to="+now.Add(-time.Hour).Format(time.RFC3339), nil)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()

	HandleGetOnlineHistory(store)(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when from is after to, got %d", rec.Code)
	}
}
