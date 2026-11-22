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

func TestHandleSessionGetSuccess(t *testing.T) {
	handler := HandleSessionGet()

	req := httptest.NewRequest(http.MethodGet, "/a/session", nil)
	req = reqctx.WithUser(req, types.User{ID: 1, Username: "admin", Role: types.RoleAdmin})
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var resp SessionInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if resp.Username != "admin" || resp.Role != types.RoleAdmin {
		t.Errorf("unexpected session info: %+v", resp)
	}
}

func TestHandleSessionGetRejectsMissingUser(t *testing.T) {
	handler := HandleSessionGet()
	req := httptest.NewRequest(http.MethodGet, "/a/session", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestHandleUserListSuccess(t *testing.T) {
	mockAuth := &db.TestMockAuthStore{
		ListUsersFunc: func() ([]types.User, error) {
			return []types.User{{ID: 1, Username: "admin", Role: types.RoleAdmin}}, nil
		},
	}
	store := &db.DataStore{Auth: mockAuth}
	handler := HandleUserList(store)

	req := httptest.NewRequest(http.MethodGet, "/api/users", nil)
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var users []types.User
	if err := json.Unmarshal(rec.Body.Bytes(), &users); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if len(users) != 1 {
		t.Errorf("expected 1 user, got %d", len(users))
	}
}

func TestHandleUserCreateSuccess(t *testing.T) {
	mockAuth := &db.TestMockAuthStore{
		GetUserByUsernameFunc: func(username string) (types.User, error) { return types.User{}, db.ErrNotFound },
		CreateUserFunc: func(username, passwordHash, role string) (types.User, error) {
			if passwordHash == "" {
				t.Errorf("expected a hashed password, got empty")
			}
			return types.User{ID: 2, Username: username, Role: role}, nil
		},
	}
	store := &db.DataStore{Auth: mockAuth}
	handler := HandleUserCreate(store, validator.New())

	body, _ := json.Marshal(UserCreateRequest{Username: "alice", Password: "correct horse", Role: types.RoleReadWrite})
	req := httptest.NewRequest(http.MethodPost, "/api/users", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var user types.User
	if err := json.Unmarshal(rec.Body.Bytes(), &user); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if user.Username != "alice" || user.Role != types.RoleReadWrite {
		t.Errorf("unexpected user: %+v", user)
	}
}

func TestHandleUserCreateRejectsDuplicateUsername(t *testing.T) {
	mockAuth := &db.TestMockAuthStore{
		GetUserByUsernameFunc: func(username string) (types.User, error) {
			return types.User{ID: 1, Username: username}, nil
		},
	}
	store := &db.DataStore{Auth: mockAuth}
	handler := HandleUserCreate(store, validator.New())

	body, _ := json.Marshal(UserCreateRequest{Username: "admin", Password: "correct horse", Role: types.RoleReadWrite})
	req := httptest.NewRequest(http.MethodPost, "/api/users", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d", rec.Code)
	}
}

func TestHandleUserDeleteRejectsAdminUser(t *testing.T) {
	mockAuth := &db.TestMockAuthStore{
		GetUserFunc: func(id int) (types.User, error) {
			return types.User{ID: id, Username: db.AdminUsername, Role: types.RoleAdmin}, nil
		},
		DeleteUserFunc: func(id int) error {
			t.Errorf("DeleteUser should not be called for the admin user")
			return nil
		},
	}
	store := &db.DataStore{Auth: mockAuth}
	handler := HandleUserDelete(store)

	req := httptest.NewRequest(http.MethodDelete, "/api/users/1", nil)
	req.SetPathValue("id", "1")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rec.Code)
	}
}

func TestHandleUserDeleteSuccess(t *testing.T) {
	var deletedID int
	mockAuth := &db.TestMockAuthStore{
		GetUserFunc: func(id int) (types.User, error) {
			return types.User{ID: id, Username: "bob", Role: types.RoleReadOnly}, nil
		},
		DeleteUserFunc: func(id int) error {
			deletedID = id
			return nil
		},
	}
	store := &db.DataStore{Auth: mockAuth}
	handler := HandleUserDelete(store)

	req := httptest.NewRequest(http.MethodDelete, "/api/users/2", nil)
	req.SetPathValue("id", "2")
	rec := httptest.NewRecorder()
	handler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if deletedID != 2 {
		t.Errorf("expected user 2 to be deleted, got %d", deletedID)
	}
}
