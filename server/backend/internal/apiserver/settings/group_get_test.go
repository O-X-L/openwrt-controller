package settings

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"controller/internal/db"
	"controller/internal/types"
)

func intPtr(v int) *int { return &v }

func TestHandleGeneralGetReturnsExistingOverrides(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
		},
		GeneralSettings: &db.TestMockGeneralSettingsStore{
			GetGeneralSettingsByGroupFunc: func(groupID int) (types.GeneralSettings, error) {
				return types.GeneralSettings{GroupID: groupID, MonitorIntervalSeconds: intPtr(30)}, nil
			},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/groups/3/settings/general", nil)
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleGeneralGet(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var gs types.GeneralSettings
	if err := json.Unmarshal(rec.Body.Bytes(), &gs); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if gs.MonitorIntervalSeconds == nil || *gs.MonitorIntervalSeconds != 30 {
		t.Errorf("unexpected settings: %+v", gs)
	}
}

func TestHandleGeneralGetSynthesizesAllNilWhenNoOverridesExist(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
		},
		GeneralSettings: &db.TestMockGeneralSettingsStore{
			GetGeneralSettingsByGroupFunc: func(groupID int) (types.GeneralSettings, error) {
				return types.GeneralSettings{}, db.ErrNotFound
			},
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/groups/3/settings/general", nil)
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleGeneralGet(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 (not 404) for a group with no overrides, got %d: %s", rec.Code, rec.Body.String())
	}
	var gs types.GeneralSettings
	if err := json.Unmarshal(rec.Body.Bytes(), &gs); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if gs.GroupID != 3 || gs.MonitorIntervalSeconds != nil || gs.StatsRetentionHours != nil {
		t.Errorf("expected an all-nil synthesized object, got %+v", gs)
	}
}

func TestHandleGeneralGetUnknownGroupReturns404(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{}, db.ErrNotFound },
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/api/groups/99/settings/general", nil)
	req.SetPathValue("id", "99")
	rec := httptest.NewRecorder()
	HandleGeneralGet(store)(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleGeneralGetInvalidID(t *testing.T) {
	store := &db.DataStore{}

	req := httptest.NewRequest(http.MethodGet, "/api/groups/abc/settings/general", nil)
	req.SetPathValue("id", "abc")
	rec := httptest.NewRecorder()
	HandleGeneralGet(store)(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}
