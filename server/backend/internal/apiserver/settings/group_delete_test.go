package settings

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"controller/internal/db"
	"controller/internal/types"
)

func TestHandleGeneralDeleteSuccess(t *testing.T) {
	deleted := -1
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{ID: id}, nil },
		},
		GeneralSettings: &db.TestMockGeneralSettingsStore{
			DeleteGeneralSettingsFunc: func(groupID int) error { deleted = groupID; return nil },
		},
	}

	req := httptest.NewRequest(http.MethodDelete, "/api/groups/3/settings/general", nil)
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleGeneralDelete(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if deleted != 3 {
		t.Errorf("expected DeleteGeneralSettings called with 3, got %d", deleted)
	}
}

func TestHandleGeneralDeleteUnknownGroupReturns404(t *testing.T) {
	store := &db.DataStore{
		Group: &db.TestMockGroupStore{
			GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{}, db.ErrNotFound },
		},
	}

	req := httptest.NewRequest(http.MethodDelete, "/api/groups/99/settings/general", nil)
	req.SetPathValue("id", "99")
	rec := httptest.NewRecorder()
	HandleGeneralDelete(store)(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleGeneralDeleteInvalidID(t *testing.T) {
	store := &db.DataStore{}

	req := httptest.NewRequest(http.MethodDelete, "/api/groups/abc/settings/general", nil)
	req.SetPathValue("id", "abc")
	rec := httptest.NewRecorder()
	HandleGeneralDelete(store)(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}
