package auth

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-playground/validator/v10"

	"controller/internal/apiserver/reqctx"
	"controller/internal/db"
	"controller/internal/types"
)

func TestHandleTokenCreateSuccess(t *testing.T) {
	mockAuth := &db.TestMockAuthStore{
		CreateAPITokenFunc: func(userID int, label string) (string, types.APIToken, error) {
			if userID != 1 || label != "my laptop" {
				t.Errorf("unexpected args: userID=%d label=%q", userID, label)
			}
			return "raw-token", types.APIToken{ID: 5, UserID: userID, Label: label}, nil
		},
	}
	store := &db.DataStore{Auth: mockAuth}
	handler := HandleTokenCreate(store, validator.New())

	body, _ := json.Marshal(TokenCreateRequest{Label: "my laptop"})
	req := httptest.NewRequest(http.MethodPost, "/a/token", bytes.NewReader(body))
	req = reqctx.WithUser(req, types.User{ID: 1, Role: types.RoleAdmin})
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp TokenCreateResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Token != "raw-token" {
		t.Errorf("expected the raw token to be returned once, got %q", resp.Token)
	}
	if resp.ID != 5 {
		t.Errorf("expected token id 5, got %d", resp.ID)
	}
}

func TestHandleTokenCreateRejectsMissingUser(t *testing.T) {
	store := &db.DataStore{Auth: &db.TestMockAuthStore{}}
	handler := HandleTokenCreate(store, validator.New())

	body, _ := json.Marshal(TokenCreateRequest{Label: "my laptop"})
	req := httptest.NewRequest(http.MethodPost, "/a/token", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 with no authenticated user in context, got %d", rec.Code)
	}
}

func TestHandleTokenCreateRejectsMissingLabel(t *testing.T) {
	store := &db.DataStore{Auth: &db.TestMockAuthStore{}}
	handler := HandleTokenCreate(store, validator.New())

	req := httptest.NewRequest(http.MethodPost, "/a/token", bytes.NewReader([]byte(`{}`)))
	req = reqctx.WithUser(req, types.User{ID: 1, Role: types.RoleAdmin})
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}
