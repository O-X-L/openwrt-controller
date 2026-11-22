package group

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-playground/validator/v10"

	"controller/internal/db"
)

func TestHandleUpdateSuccess(t *testing.T) {
	var gotID int
	var gotName string
	store := &db.DataStore{Group: &db.TestMockGroupStore{
		RenameGroupFunc: func(id int, prettyName string) error {
			gotID, gotName = id, prettyName
			return nil
		},
	}}
	handler := HandleUpdate(store, validator.New())

	body, _ := json.Marshal(UpdateRequest{PrettyName: "Renamed"})
	req := httptest.NewRequest(http.MethodPatch, "/api/groups/3", bytes.NewReader(body))
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if gotID != 3 || gotName != "Renamed" {
		t.Errorf("expected RenameGroup(3, \"Renamed\"), got RenameGroup(%d, %q)", gotID, gotName)
	}
}

func TestHandleUpdateNotFound(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{
		RenameGroupFunc: func(id int, prettyName string) error { return db.ErrNotFound },
	}}
	handler := HandleUpdate(store, validator.New())

	body, _ := json.Marshal(UpdateRequest{PrettyName: "Renamed"})
	req := httptest.NewRequest(http.MethodPatch, "/api/groups/99", bytes.NewReader(body))
	req.SetPathValue("id", "99")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleUpdateRejectsMissingPrettyName(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{}}
	handler := HandleUpdate(store, validator.New())

	req := httptest.NewRequest(http.MethodPatch, "/api/groups/3", bytes.NewReader([]byte(`{}`)))
	req.SetPathValue("id", "3")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleUpdateInvalidID(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{}}
	handler := HandleUpdate(store, validator.New())

	body, _ := json.Marshal(UpdateRequest{PrettyName: "Renamed"})
	req := httptest.NewRequest(http.MethodPatch, "/api/groups/abc", bytes.NewReader(body))
	req.SetPathValue("id", "abc")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}
