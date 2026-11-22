package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"controller/internal/apiserver/reqctx"
	"controller/internal/db"
	"controller/internal/types"
)

func TestHandleTokenListSuccess(t *testing.T) {
	mockAuth := &db.TestMockAuthStore{
		ListAPITokensFunc: func(userID int) ([]types.APIToken, error) {
			return []types.APIToken{{ID: 1, UserID: userID, Label: "a"}}, nil
		},
	}
	store := &db.DataStore{Auth: mockAuth}
	handler := HandleTokenList(store)

	req := httptest.NewRequest(http.MethodGet, "/a/token", nil)
	req = reqctx.WithUser(req, types.User{ID: 7, Role: types.RoleAdmin})
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	var tokens []types.APIToken
	if err := json.Unmarshal(rec.Body.Bytes(), &tokens); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if len(tokens) != 1 || tokens[0].UserID != 7 {
		t.Errorf("unexpected tokens: %+v", tokens)
	}
}

func TestHandleTokenListRejectsMissingUser(t *testing.T) {
	store := &db.DataStore{Auth: &db.TestMockAuthStore{}}
	handler := HandleTokenList(store)

	req := httptest.NewRequest(http.MethodGet, "/a/token", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}
