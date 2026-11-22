package device

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"controller/internal/db"
)

func TestHandleDeleteSuccess(t *testing.T) {
	deleted := -1
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		DeleteDeviceFunc: func(id int) error { deleted = id; return nil },
	}}

	req := httptest.NewRequest(http.MethodDelete, "/api/devices/3", nil)
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDelete(store)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if deleted != 3 {
		t.Errorf("expected DeleteDevice to be called with id 3, got %d", deleted)
	}
}

func TestHandleDeleteNotFound(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		DeleteDeviceFunc: func(id int) error { return db.ErrNotFound },
	}}

	req := httptest.NewRequest(http.MethodDelete, "/api/devices/3", nil)
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	HandleDelete(store)(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleDeleteInvalidID(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{}}

	req := httptest.NewRequest(http.MethodDelete, "/api/devices/abc", nil)
	req.SetPathValue("id", "abc")
	rec := httptest.NewRecorder()
	HandleDelete(store)(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}
