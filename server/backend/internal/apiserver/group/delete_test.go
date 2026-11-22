package group

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"controller/internal/db"
)

func TestHandleDeleteSuccess(t *testing.T) {
	deleted := -1
	store := &db.DataStore{Group: &db.TestMockGroupStore{
		DeleteGroupFunc: func(id int) error { deleted = id; return nil },
	}}

	req := httptest.NewRequest(http.MethodDelete, "/api/groups/3", nil)
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDelete(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if deleted != 3 {
		t.Errorf("expected DeleteGroup to be called with id 3, got %d", deleted)
	}
}

func TestHandleDeleteNotFound(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{
		DeleteGroupFunc: func(id int) error { return db.ErrNotFound },
	}}

	req := httptest.NewRequest(http.MethodDelete, "/api/groups/99", nil)
	req.SetPathValue("id", "99")
	rec := httptest.NewRecorder()
	HandleDelete(store)(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleDeleteProtectedReturns400(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{
		DeleteGroupFunc: func(id int) error { return db.ErrGroupProtected },
	}}

	req := httptest.NewRequest(http.MethodDelete, "/api/groups/1", nil)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	HandleDelete(store)(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleDeleteHasChildrenReturns400(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{
		DeleteGroupFunc: func(id int) error { return db.ErrGroupHasChildren },
	}}

	req := httptest.NewRequest(http.MethodDelete, "/api/groups/3", nil)
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDelete(store)(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleDeleteHasDevicesReturns400(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{
		DeleteGroupFunc: func(id int) error { return db.ErrGroupHasDevices },
	}}

	req := httptest.NewRequest(http.MethodDelete, "/api/groups/3", nil)
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDelete(store)(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleDeleteInvalidID(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{}}

	req := httptest.NewRequest(http.MethodDelete, "/api/groups/abc", nil)
	req.SetPathValue("id", "abc")
	rec := httptest.NewRecorder()
	HandleDelete(store)(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}
