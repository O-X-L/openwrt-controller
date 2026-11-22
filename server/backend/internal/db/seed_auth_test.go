package db

import (
	"errors"
	"os"
	"testing"

	"controller/internal/config"
	"controller/internal/types"
	"controller/internal/util"
)

func testHash(t *testing.T, password string) string {
	t.Helper()
	hash, err := util.Argon2HashSecret(password)
	if err != nil {
		t.Fatalf("Argon2HashSecret failed: %v", err)
	}
	return hash
}

func TestSeedInitialAdminPasswordFailsFastWhenUnset(t *testing.T) {
	os.Unsetenv(config.ENV_INITIAL_ADMIN_PWD_HASH)
	gormDB := newTestDB(t)

	if err := seedInitialAdminPassword(gormDB); !errors.Is(err, ErrNoInitialAdminPassword) {
		t.Errorf("expected ErrNoInitialAdminPassword, got %v", err)
	}
}

func TestSeedInitialAdminPasswordFailsFastWhenInvalidHash(t *testing.T) {
	os.Setenv(config.ENV_INITIAL_ADMIN_PWD_HASH, "not-a-hash")
	defer os.Unsetenv(config.ENV_INITIAL_ADMIN_PWD_HASH)
	gormDB := newTestDB(t)

	if err := seedInitialAdminPassword(gormDB); !errors.Is(err, ErrInvalidInitialAdminPassword) {
		t.Errorf("expected ErrInvalidInitialAdminPassword, got %v", err)
	}
}

func TestSeedInitialAdminPasswordSucceedsWithValidHash(t *testing.T) {
	os.Setenv(config.ENV_INITIAL_ADMIN_PWD_HASH, testHash(t, "s3cr3t"))
	defer os.Unsetenv(config.ENV_INITIAL_ADMIN_PWD_HASH)
	gormDB := newTestDB(t)

	if err := seedInitialAdminPassword(gormDB); err != nil {
		t.Fatalf("seedInitialAdminPassword failed: %v", err)
	}

	store := &DefaultAuthStore{DB: gormDB}
	admin, err := store.GetUserByUsername(AdminUsername)
	if err != nil {
		t.Fatalf("GetUserByUsername(admin) failed: %v", err)
	}
	if admin.Role != types.RoleAdmin {
		t.Errorf("expected the seeded admin's role to be admin, got %q", admin.Role)
	}
	if _, err := store.ValidatePassword(AdminUsername, "s3cr3t"); err != nil {
		t.Errorf("expected the seeded admin password to validate, got %v", err)
	}
}

func TestSeedInitialAdminPasswordSetsPasswordWhenAdminHasNone(t *testing.T) {
	gormDB := newTestDB(t)
	store := &DefaultAuthStore{DB: gormDB}
	if _, err := store.CreateUser(AdminUsername, "", ""); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	os.Setenv(config.ENV_INITIAL_ADMIN_PWD_HASH, testHash(t, "reset-me"))
	defer os.Unsetenv(config.ENV_INITIAL_ADMIN_PWD_HASH)

	if err := seedInitialAdminPassword(gormDB); err != nil {
		t.Fatalf("seedInitialAdminPassword failed: %v", err)
	}

	admin, err := store.GetUserByUsername(AdminUsername)
	if err != nil {
		t.Fatalf("GetUserByUsername(admin) failed: %v", err)
	}
	if admin.Role != types.RoleAdmin {
		t.Errorf("expected the admin role to be backfilled to admin, got %q", admin.Role)
	}
	if _, err := store.ValidatePassword(AdminUsername, "reset-me"); err != nil {
		t.Errorf("expected the reset password to validate, got %v", err)
	}
}

func TestSeedInitialAdminPasswordIgnoresEnvVarWhenAdminHasPassword(t *testing.T) {
	gormDB := newTestDB(t)
	store := &DefaultAuthStore{DB: gormDB}
	if _, err := store.CreateUser(AdminUsername, testHash(t, "keep-me"), types.RoleAdmin); err != nil {
		t.Fatalf("CreateUser failed: %v", err)
	}

	os.Setenv(config.ENV_INITIAL_ADMIN_PWD_HASH, testHash(t, "other"))
	defer os.Unsetenv(config.ENV_INITIAL_ADMIN_PWD_HASH)

	if err := seedInitialAdminPassword(gormDB); err != nil {
		t.Fatalf("seedInitialAdminPassword failed: %v", err)
	}

	if _, err := store.ValidatePassword(AdminUsername, "keep-me"); err != nil {
		t.Errorf("expected the existing admin password to be left unchanged, got %v", err)
	}
	if _, err := store.ValidatePassword(AdminUsername, "other"); err == nil {
		t.Errorf("expected the env var to be ignored when the admin already has a password")
	}
}
