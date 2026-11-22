package settings

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-playground/validator/v10"

	"controller/internal/db"
	"controller/internal/types"
)

func TestHandleGeneralPutSuccess(t *testing.T) {
	var gotMonitor, gotStats *int
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
		},
		GeneralSettings: &db.TestMockGeneralSettingsStore{
			UpsertGeneralSettingsFunc: func(groupID int, monitorIntervalSeconds, statsRetentionHours *int) (types.GeneralSettings, error) {
				gotMonitor, gotStats = monitorIntervalSeconds, statsRetentionHours
				return types.GeneralSettings{GroupID: groupID, MonitorIntervalSeconds: monitorIntervalSeconds, StatsRetentionHours: statsRetentionHours}, nil
			},
		},
	}

	body, _ := json.Marshal(PutRequest{MonitorIntervalSeconds: intPtr(30)})
	req := httptest.NewRequest(http.MethodPut, "/api/groups/3/settings/general", bytes.NewReader(body))
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleGeneralPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if gotMonitor == nil || *gotMonitor != 30 || gotStats != nil {
		t.Errorf("expected Upsert called with (30, nil), got (%v, %v)", gotMonitor, gotStats)
	}
}

func TestHandleGeneralPutRejectsNonPositiveValue(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{}}

	body, _ := json.Marshal(PutRequest{MonitorIntervalSeconds: intPtr(0)})
	req := httptest.NewRequest(http.MethodPut, "/api/groups/3/settings/general", bytes.NewReader(body))
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleGeneralPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleGeneralPutRejectsMalformedJSON(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{}}

	req := httptest.NewRequest(http.MethodPut, "/api/groups/3/settings/general", bytes.NewReader([]byte(`not-json`)))
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleGeneralPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleGeneralPutUnknownGroupReturns404(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{}, db.ErrNotFound },
		},
	}

	body, _ := json.Marshal(PutRequest{MonitorIntervalSeconds: intPtr(30)})
	req := httptest.NewRequest(http.MethodPut, "/api/groups/99/settings/general", bytes.NewReader(body))
	req.SetPathValue("id", "99")
	rec := httptest.NewRecorder()
	HandleGeneralPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleGeneralPutInvalidID(t *testing.T) {
	store := &db.DataStore{}

	body, _ := json.Marshal(PutRequest{MonitorIntervalSeconds: intPtr(30)})
	req := httptest.NewRequest(http.MethodPut, "/api/groups/abc/settings/general", bytes.NewReader(body))
	req.SetPathValue("id", "abc")
	rec := httptest.NewRecorder()
	HandleGeneralPut(store, validator.New())(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}
