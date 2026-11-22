package db

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"controller/internal/types"
)

// createAdmin seeds the "admin" user (role admin, no password) and returns
// it - the equivalent of the old token-only model's GetOrCreateAdminUser.
func createAdmin(t *testing.T, store *DefaultAuthStore) types.User {
	t.Helper()
	admin, err := store.CreateUser(AdminUsername, "", types.RoleAdmin)
	if err != nil {
		t.Fatalf("failed to create admin user: %v", err)
	}
	return admin
}

func TestCreateUserAndValidatePassword(t *testing.T) {
	store := newTestAuthStore(t)
	hash := testHash(t, "correct horse battery staple")

	user, err := store.CreateUser("alice", hash, types.RoleReadWrite)
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}
	if user.Role != types.RoleReadWrite {
		t.Errorf("expected role read-write, got %q", user.Role)
	}

	got, err := store.ValidatePassword("alice", "correct horse battery staple")
	if err != nil {
		t.Fatalf("ValidatePassword failed: %v", err)
	}
	if got.ID != user.ID || got.Role != types.RoleReadWrite {
		t.Errorf("unexpected user: %+v", got)
	}
}

func TestValidatePasswordRejectsWrongPassword(t *testing.T) {
	store := newTestAuthStore(t)
	if _, err := store.CreateUser("alice", testHash(t, "correct"), types.RoleAdmin); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}
	if _, err := store.ValidatePassword("alice", "wrong"); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound for a wrong password, got %v", err)
	}
}

func TestValidatePasswordRejectsUnknownUser(t *testing.T) {
	store := newTestAuthStore(t)
	if _, err := store.ValidatePassword("nobody", "whatever"); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound for an unknown user, got %v", err)
	}
}

func TestListUsers(t *testing.T) {
	store := newTestAuthStore(t)
	if _, err := store.CreateUser("alice", "", types.RoleReadWrite); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}
	if _, err := store.CreateUser("bob", "", types.RoleReadOnly); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	users, err := store.ListUsers()
	if err != nil {
		t.Fatalf("ListUsers failed: %v", err)
	}
	if len(users) != 2 {
		t.Errorf("expected 2 users, got %d", len(users))
	}
}

func TestUpdateUserRoleAndSetPassword(t *testing.T) {
	store := newTestAuthStore(t)
	alice, err := store.CreateUser("alice", testHash(t, "old"), types.RoleReadOnly)
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	if err := store.UpdateUserRole(alice.ID, types.RoleReadWrite); err != nil {
		t.Fatalf("UpdateUserRole failed: %v", err)
	}
	if err := store.SetUserPassword(alice.ID, testHash(t, "new")); err != nil {
		t.Fatalf("SetUserPassword failed: %v", err)
	}

	got, err := store.GetUser(alice.ID)
	if err != nil {
		t.Fatalf("GetUser failed: %v", err)
	}
	if got.Role != types.RoleReadWrite {
		t.Errorf("expected role read-write after update, got %q", got.Role)
	}
	if _, err := store.ValidatePassword("alice", "new"); err != nil {
		t.Errorf("expected the new password to validate, got %v", err)
	}
	if _, err := store.ValidatePassword("alice", "old"); err == nil {
		t.Errorf("expected the old password to no longer validate")
	}
}

func TestDeleteUser(t *testing.T) {
	store := newTestAuthStore(t)
	bob, err := store.CreateUser("bob", "", types.RoleReadOnly)
	if err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	if err := store.DeleteUser(bob.ID); err != nil {
		t.Fatalf("DeleteUser failed: %v", err)
	}
	if _, err := store.GetUser(bob.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound after deletion, got %v", err)
	}
}

func TestHasAnyUser(t *testing.T) {
	store := newTestAuthStore(t)
	has, err := store.HasAnyUser()
	if err != nil {
		t.Fatalf("HasAnyUser failed: %v", err)
	}
	if has {
		t.Errorf("expected no users on a fresh DB")
	}

	if _, err := store.CreateUser("alice", "", types.RoleAdmin); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}
	has, err = store.HasAnyUser()
	if err != nil {
		t.Fatalf("HasAnyUser failed: %v", err)
	}
	if !has {
		t.Errorf("expected users after creating one")
	}
}

func TestCreateAPITokenRoundTrip(t *testing.T) {
	store := newTestAuthStore(t)
	admin := createAdmin(t, store)

	raw, tok, err := store.CreateAPIToken(admin.ID, "test token")
	if err != nil {
		t.Fatalf("CreateAPIToken failed: %v", err)
	}
	if _, err := uuid.Parse(raw); err != nil {
		t.Errorf("expected raw token to be a valid UUID, got %q: %v", raw, err)
	}
	if tok.TokenHash == raw {
		t.Errorf("expected the stored hash to differ from the raw token")
	}

	user, gotTok, err := store.ValidateAPIToken(raw)
	if err != nil {
		t.Fatalf("ValidateAPIToken failed for a freshly-created token: %v", err)
	}
	if user.ID != admin.ID {
		t.Errorf("expected user id %d, got %d", admin.ID, user.ID)
	}
	if gotTok.ID != tok.ID {
		t.Errorf("expected token id %d, got %d", tok.ID, gotTok.ID)
	}
}

func TestValidateAPITokenRejectsWrongToken(t *testing.T) {
	store := newTestAuthStore(t)
	admin := createAdmin(t, store)
	if _, _, err := store.CreateAPIToken(admin.ID, "test token"); err != nil {
		t.Fatalf("CreateAPIToken failed: %v", err)
	}

	other, err := uuid.NewRandom()
	if err != nil {
		t.Fatalf("failed to generate a random uuid: %v", err)
	}
	if _, _, err := store.ValidateAPIToken(other.String()); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound for an unknown token, got %v", err)
	}
}

func TestValidateAPITokenRejectsMalformedToken(t *testing.T) {
	store := newTestAuthStore(t)
	if _, _, err := store.ValidateAPIToken("not-a-uuid"); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound for a malformed token, got %v", err)
	}
}

func TestValidateAPITokenIsCaseInsensitive(t *testing.T) {
	store := newTestAuthStore(t)
	admin := createAdmin(t, store)
	raw, _, err := store.CreateAPIToken(admin.ID, "test token")
	if err != nil {
		t.Fatalf("CreateAPIToken failed: %v", err)
	}

	upper := strings.ToUpper(raw)
	if _, _, err := store.ValidateAPIToken(upper); err != nil {
		t.Errorf("expected an uppercased UUID to still validate, got %v", err)
	}
}

func TestValidateAPITokenRejectsRevokedToken(t *testing.T) {
	store := newTestAuthStore(t)
	admin := createAdmin(t, store)
	raw, tok, err := store.CreateAPIToken(admin.ID, "test token")
	if err != nil {
		t.Fatalf("CreateAPIToken failed: %v", err)
	}

	if err := store.RevokeAPIToken(tok.ID); err != nil {
		t.Fatalf("RevokeAPIToken failed: %v", err)
	}
	if _, _, err := store.ValidateAPIToken(raw); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound for a revoked token, got %v", err)
	}
}

func TestRevokeAPITokenUnknownIDReturnsErrNotFound(t *testing.T) {
	store := newTestAuthStore(t)
	if err := store.RevokeAPIToken(999); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestListAPITokensOmitsRevoked(t *testing.T) {
	store := newTestAuthStore(t)
	admin := createAdmin(t, store)

	_, keep, err := store.CreateAPIToken(admin.ID, "keep")
	if err != nil {
		t.Fatalf("CreateAPIToken failed: %v", err)
	}
	_, revoke, err := store.CreateAPIToken(admin.ID, "revoke me")
	if err != nil {
		t.Fatalf("CreateAPIToken failed: %v", err)
	}
	if err := store.RevokeAPIToken(revoke.ID); err != nil {
		t.Fatalf("RevokeAPIToken failed: %v", err)
	}

	tokens, err := store.ListAPITokens(admin.ID)
	if err != nil {
		t.Fatalf("ListAPITokens failed: %v", err)
	}
	if len(tokens) != 1 || tokens[0].ID != keep.ID {
		t.Errorf("expected only the non-revoked token, got %+v", tokens)
	}
}

func TestCreateAndGetSession(t *testing.T) {
	store := newTestAuthStore(t)
	admin := createAdmin(t, store)

	sess, err := store.CreateSession(admin.ID)
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}
	if sess.ID == "" || sess.CSRFToken == "" {
		t.Fatalf("expected a non-empty session id and CSRF token, got %+v", sess)
	}

	got, err := store.GetSession(sess.ID)
	if err != nil {
		t.Fatalf("GetSession failed: %v", err)
	}
	if got.UserID != admin.ID || got.CSRFToken != sess.CSRFToken {
		t.Errorf("unexpected session: %+v", got)
	}
}

func TestGetSessionRejectsExpiredSession(t *testing.T) {
	store := newTestAuthStore(t)
	admin := createAdmin(t, store)
	sess, err := store.CreateSession(admin.ID)
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}

	if err := store.DB.Model(&sess).Update("expires_at", time.Now().Add(-time.Minute)).Error; err != nil {
		t.Fatalf("failed to force-expire session: %v", err)
	}

	if _, err := store.GetSession(sess.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound for an expired session, got %v", err)
	}
}

func TestDeleteSessionIsIdempotent(t *testing.T) {
	store := newTestAuthStore(t)
	admin := createAdmin(t, store)
	sess, err := store.CreateSession(admin.ID)
	if err != nil {
		t.Fatalf("CreateSession failed: %v", err)
	}

	if err := store.DeleteSession(sess.ID); err != nil {
		t.Fatalf("DeleteSession failed: %v", err)
	}
	if err := store.DeleteSession(sess.ID); err != nil {
		t.Errorf("expected a second delete of the same (already-gone) session to still succeed, got %v", err)
	}
	if _, err := store.GetSession(sess.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound after deletion, got %v", err)
	}
}
