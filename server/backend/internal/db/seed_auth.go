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
// InitDB (wrapped, so errors.Is still finds them) when this is the very
// first startup (zero User rows exist yet) and config.GetInitialAdminPasswordHash
// can't be used to seed one - cmd/controller's main.go switches on these to
// print a tailored, actionable message before exiting, the same way it
// hard-fails on OWC_ROOT_CA_CERT being unset.
var (
	ErrNoInitialAdminPassword      = errors.New("no user exists yet and " + config.ENV_INITIAL_ADMIN_PWD_HASH + " is not set")
	ErrInvalidInitialAdminPassword = errors.New(config.ENV_INITIAL_ADMIN_PWD_HASH + " is not a valid argon2 password hash")
)

// seedInitialAdminPassword is called once at every startup (see InitDB),
// mirroring seedDefaultGroups' own idempotent style. Its three paths:
//
//   - A genuinely fresh DB (zero User rows): OWC_INITIAL_ADMIN_PWD_HASH is
//     required and used to create the "admin" user - fail fast (sentinel
//     errors above) rather than leaving auth unusable.
//   - An existing admin whose stored password_hash is empty: the env var is
//     applied, which is also the CLI-based password-reset path (clear the
//     admin's password_hash, set this var, restart).
//   - Otherwise: the env var is ignored (a warning is logged when it is set
//     but the admin already has a password).
//
// The pre-existing admin row's role is also backfilled to "admin" here (rows
// migrated from before roles existed default to an empty role).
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
