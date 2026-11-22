package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"controller/internal/apiserver/reqctx"
	"controller/internal/db"
	"controller/internal/types"
)

func TestHandleTokenDeleteSuccess(t *testing.T) {
	var revokedID int
	mockAuth := &db.TestMockAuthStore{
		GetAPITokenFunc: func(id int) (types.APIToken, error) {
			return types.APIToken{ID: id, UserID: 1}, nil
		},
		RevokeAPITokenFunc: func(id int) error {
			revokedID = id
			return nil
		},
	}
	store := &db.DataStore{Auth: mockAuth}
	handler := HandleTokenDelete(store)

	req := httptest.NewRequest(http.MethodDelete, "/a/token/5", nil)
	req.SetPathValue("id", "5")
	req = reqctx.WithUser(req, types.User{ID: 1, Role: types.RoleAdmin})
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if revokedID != 5 {
		t.Errorf("expected token id 5 to be revoked, got %d", revokedID)
	}
}

func TestHandleTokenDeleteRejectsOtherUsersToken(t *testing.T) {
	mockAuth := &db.TestMockAuthStore{
		GetAPITokenFunc: func(id int) (types.APIToken, error) {
			return types.APIToken{ID: id, UserID: 999}, nil // belongs to someone else
		},
		RevokeAPITokenFunc: func(id int) error {
			t.Errorf("RevokeAPIToken should not be called for another user's token")
			return nil
		},
	}
	store := &db.DataStore{Auth: mockAuth}
	handler := HandleTokenDelete(store)

	req := httptest.NewRequest(http.MethodDelete, "/a/token/5", nil)
	req.SetPathValue("id", "5")
	req = reqctx.WithUser(req, types.User{ID: 1, Role: types.RoleReadWrite})
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rec.Code)
	}
}

func TestHandleTokenDeleteAllowsAdminToRevokeAnyToken(t *testing.T) {
	mockAuth := &db.TestMockAuthStore{
		GetAPITokenFunc: func(id int) (types.APIToken, error) {
			return types.APIToken{ID: id, UserID: 999}, nil
		},
		RevokeAPITokenFunc: func(id int) error { return nil },
	}
	store := &db.DataStore{Auth: mockAuth}
	handler := HandleTokenDelete(store)

	req := httptest.NewRequest(http.MethodDelete, "/a/token/5", nil)
	req.SetPathValue("id", "5")
	req = reqctx.WithUser(req, types.User{ID: 1, Role: types.RoleAdmin})
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}

func TestHandleTokenDeleteUnknownIDReturns404(t *testing.T) {
	mockAuth := &db.TestMockAuthStore{
		GetAPITokenFunc: func(id int) (types.APIToken, error) { return types.APIToken{}, db.ErrNotFound },
	}
	store := &db.DataStore{Auth: mockAuth}
	handler := HandleTokenDelete(store)

	req := httptest.NewRequest(http.MethodDelete, "/a/token/99", nil)
	req.SetPathValue("id", "99")
	req = reqctx.WithUser(req, types.User{ID: 1, Role: types.RoleAdmin})
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleTokenDeleteRejectsInvalidID(t *testing.T) {
	store := &db.DataStore{Auth: &db.TestMockAuthStore{}}
	handler := HandleTokenDelete(store)

	req := httptest.NewRequest(http.MethodDelete, "/a/token/abc", nil)
	req.SetPathValue("id", "abc")
	req = reqctx.WithUser(req, types.User{ID: 1, Role: types.RoleAdmin})
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestHandleTokenDeleteRejectsMissingUser(t *testing.T) {
	store := &db.DataStore{Auth: &db.TestMockAuthStore{}}
	handler := HandleTokenDelete(store)

	req := httptest.NewRequest(http.MethodDelete, "/a/token/5", nil)
	req.SetPathValue("id", "5")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}
