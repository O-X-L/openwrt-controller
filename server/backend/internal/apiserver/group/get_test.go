package group

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"controller/internal/db"
	"controller/internal/types"
)

func TestHandleGetFound(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{
		GetGroupByIDFunc: func(id int) (types.Group, error) {
			if id != 7 {
				t.Errorf("unexpected id passed to store: %d", id)
			}
			return types.Group{ID: 7, PrettyName: "Building A"}, nil
		},
	}}

	req := httptest.NewRequest(http.MethodGet, "/api/groups/7", nil)
	req.SetPathValue("id", "7")
	rec := httptest.NewRecorder()
	HandleGet(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var g types.Group
	if err := json.Unmarshal(rec.Body.Bytes(), &g); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if g.ID != 7 || g.PrettyName != "Building A" {
		t.Errorf("unexpected group: %+v", g)
	}
}

func TestHandleGetNotFound(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{
		GetGroupByIDFunc: func(id int) (types.Group, error) { return types.Group{}, db.ErrNotFound },
	}}

	req := httptest.NewRequest(http.MethodGet, "/api/groups/99", nil)
	req.SetPathValue("id", "99")
	rec := httptest.NewRecorder()
	HandleGet(store)(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleGetInvalidID(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{}}

	req := httptest.NewRequest(http.MethodGet, "/api/groups/abc", nil)
	req.SetPathValue("id", "abc")
	rec := httptest.NewRecorder()
	HandleGet(store)(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}
