package group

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

func TestHandleCreateSuccess(t *testing.T) {
	mockStore := &db.TestMockGroupStore{
		AddGroupFunc: func(parentID int, prettyName string) (types.Group, error) {
			if parentID != 2 || prettyName != "Building A" {
				t.Errorf("unexpected args: parentID=%d prettyName=%q", parentID, prettyName)
			}
			return types.Group{ID: 3, ParentID: &parentID, PrettyName: prettyName}, nil
		},
	}
	store := &db.DataStore{Group: mockStore}
	handler := HandleCreate(store, validator.New())

	body, _ := json.Marshal(CreateRequest{ParentID: 2, PrettyName: "Building A"})
	req := httptest.NewRequest(http.MethodPost, "/api/groups", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	var g types.Group
	if err := json.Unmarshal(rec.Body.Bytes(), &g); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if g.ID != 3 || g.PrettyName != "Building A" {
		t.Errorf("unexpected group: %+v", g)
	}
}

func TestHandleCreateRejectsMissingFields(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{}}
	handler := HandleCreate(store, validator.New())

	req := httptest.NewRequest(http.MethodPost, "/api/groups", bytes.NewReader([]byte(`{}`)))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleCreateRejectsMalformedJSON(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{}}
	handler := HandleCreate(store, validator.New())

	req := httptest.NewRequest(http.MethodPost, "/api/groups", bytes.NewReader([]byte(`not-json`)))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleCreateUnknownParentReturns400(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{
		AddGroupFunc: func(parentID int, prettyName string) (types.Group, error) {
			return types.Group{}, db.ErrNotFound
		},
	}}
	handler := HandleCreate(store, validator.New())

	body, _ := json.Marshal(CreateRequest{ParentID: 99, PrettyName: "Orphan"})
	req := httptest.NewRequest(http.MethodPost, "/api/groups", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleCreateMaxDepthExceededReturns400(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{
		AddGroupFunc: func(parentID int, prettyName string) (types.Group, error) {
			return types.Group{}, db.ErrMaxDepthExceeded
		},
	}}
	handler := HandleCreate(store, validator.New())

	body, _ := json.Marshal(CreateRequest{ParentID: 2, PrettyName: "Too Deep"})
	req := httptest.NewRequest(http.MethodPost, "/api/groups", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleCreateStoreErrorReturns500(t *testing.T) {
	store := &db.DataStore{Group: &db.TestMockGroupStore{
		AddGroupFunc: func(parentID int, prettyName string) (types.Group, error) {
			return types.Group{}, errStoreFailure
		},
	}}
	handler := HandleCreate(store, validator.New())

	body, _ := json.Marshal(CreateRequest{ParentID: 2, PrettyName: "Building A"})
	req := httptest.NewRequest(http.MethodPost, "/api/groups", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
}
