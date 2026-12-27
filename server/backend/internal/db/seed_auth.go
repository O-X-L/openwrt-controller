package db

import (
	"errors"
	"log/slog"

	"gorm.io/gorm"

	"controller/internal/config"
	"controller/internal/types"
	"controller/internal/util"
)

// ErrNoInitialAdminPassword/ErrInvalidInitialAdminPassword are returned by
// InitDB (wrapped, so errors.Is still finds them) on first startup (zero
// User rows) when config.GetInitialAdminPasswordHash can't seed one -
// cmd/controller's main.go switches on these to print a tailored message.
var (
	ErrNoInitialAdminPassword      = errors.New("no user exists yet and " + config.ENV_INITIAL_ADMIN_PWD_HASH + " is not set")
	ErrInvalidInitialAdminPassword = errors.New(config.ENV_INITIAL_ADMIN_PWD_HASH + " is not a valid argon2 password hash")
)

// seedInitialAdminPassword is called once at every startup (see InitDB),
// idempotently. Its three paths:
//
//   - Fresh DB (zero User rows): OWC_INITIAL_ADMIN_PWD_HASH is required and
//     used to create "admin" - fail fast (sentinel errors above) rather than
//     leaving auth unusable.
//   - Existing admin with empty password_hash: the env var is applied (also
//     the CLI password-reset path: clear the hash, set the var, restart).
//   - Otherwise: the env var is ignored (warned when set but unused).
//
// An admin row's empty role is also backfilled to "admin" here (rows from
// before roles existed).
func seedInitialAdminPassword(gormDB *gorm.DB) error {
	store := &DefaultAuthStore{DB: gormDB}
	hash := config.GetInitialAdminPasswordHash()

	hasUsers, err := store.HasAnyUser()
	if err != nil {
		return err
	}

	if !hasUsers {
		if hash == "" {
			return ErrNoInitialAdminPassword
		}
		if !util.IsValidArgon2Hash(hash) {
			return ErrInvalidInitialAdminPassword
		}
		if _, err := store.CreateUser(AdminUsername, hash, types.RoleAdmin); err != nil {
			return err
		}
		slog.Info("seeded initial admin user from " + config.ENV_INITIAL_ADMIN_PWD_HASH)
		return nil
	}

	admin, err := store.GetUserByUsername(AdminUsername)
	if err != nil {
		return err
	}

	if admin.Role == "" {
		if err := store.UpdateUserRole(admin.ID, types.RoleAdmin); err != nil {
			return err
		}
		slog.Info("backfilled the admin user's role to admin")
	}

	switch {
	case hash == "" && admin.PasswordHash == "":
		slog.Warn("admin user has no password hash - web login is impossible until " + config.ENV_INITIAL_ADMIN_PWD_HASH + " is set (existing API tokens still work)")
	case hash != "" && admin.PasswordHash == "":
		if !util.IsValidArgon2Hash(hash) {
			return ErrInvalidInitialAdminPassword
		}
		if err := store.SetUserPassword(admin.ID, hash); err != nil {
			return err
		}
		slog.Info("set the admin password from " + config.ENV_INITIAL_ADMIN_PWD_HASH)
	case hash != "":
		slog.Warn(config.ENV_INITIAL_ADMIN_PWD_HASH + " is set but ignored - the admin user already has a password")
	}
	return nil
}
