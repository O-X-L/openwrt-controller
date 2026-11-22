package main

import (
	"path/filepath"
	"testing"

	"gorm.io/gorm"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/types"
	"controller/internal/util"
)

func newResetTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	t.Setenv(config.ENV_DB_DRIVER, "sqlite")
	t.Setenv("DB_PATH", filepath.Join(t.TempDir(), "controller_sqlite.db"))

	gormDB, err := openDB()
	if err != nil {
		t.Fatalf("openDB failed: %v", err)
	}
	if err := gormDB.AutoMigrate(&types.User{}); err != nil {
		t.Fatalf("AutoMigrate failed: %v", err)
	}
	return gormDB
}

func TestResetAdminPasswordUpdatesAndValidates(t *testing.T) {
	gormDB := newResetTestDB(t)

	oldHash, err := util.Argon2HashSecret("old-password")
	if err != nil {
		t.Fatalf("Argon2HashSecret failed: %v", err)
	}
	if err := gormDB.Create(&types.User{Username: db.AdminUsername, PasswordHash: oldHash, Role: types.RoleAdmin}).Error; err != nil {
		t.Fatalf("failed to seed admin: %v", err)
	}

	newHash, err := util.Argon2HashSecret("new-password")
	if err != nil {
		t.Fatalf("Argon2HashSecret failed: %v", err)
	}
	affected, err := resetAdminPassword(gormDB, newHash)
	if err != nil {
		t.Fatalf("resetAdminPassword failed: %v", err)
	}
	if affected != 1 {
		t.Fatalf("expected 1 affected row, got %d", affected)
	}

	var admin types.User
	if err := gormDB.Where("username = ?", db.AdminUsername).First(&admin).Error; err != nil {
		t.Fatalf("failed to reload admin: %v", err)
	}
	ok, err := util.Argon2CompareSecret("new-password", admin.PasswordHash)
	if err != nil || !ok {
		t.Errorf("expected the new password to validate, ok=%v err=%v", ok, err)
	}
	ok, _ = util.Argon2CompareSecret("old-password", admin.PasswordHash)
	if ok {
		t.Errorf("expected the old password to no longer validate")
	}
}

func TestResetAdminPasswordReportsZeroWhenNoAdmin(t *testing.T) {
	gormDB := newResetTestDB(t)

	affected, err := resetAdminPassword(gormDB, "whatever")
	if err != nil {
		t.Fatalf("resetAdminPassword failed: %v", err)
	}
	if affected != 0 {
		t.Fatalf("expected 0 affected rows with no admin user, got %d", affected)
	}
}
