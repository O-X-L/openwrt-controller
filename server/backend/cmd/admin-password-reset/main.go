// Command admin-password-reset writes a fresh Argon2 hash for the "admin" user directly into the
// controller's DB - no restart needed, since password_hash is read on every login. It targets the
// backend the controller is configured for: postgres (OWC_DB_DRIVER) via the same DSN as
// config.GetPSQLConnection, else sqlite at $DB_PATH with db.SQLiteDSN. Normally invoked via
// scripts/admin-password-reset.sh:
//
//	go run ./cmd/admin-password-reset
package main

import (
	"fmt"
	"os"

	glebarezsqlite "github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/types"
	"controller/internal/util"
)

func main() {
	password, err := util.ReadPassword(os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	hash, err := util.Argon2HashSecret(password)
	if err != nil {
		fmt.Fprintln(os.Stderr, "failed to hash password:", err)
		os.Exit(1)
	}

	gormDB, err := openDB()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	affected, err := resetAdminPassword(gormDB, hash)
	if err != nil {
		fmt.Fprintln(os.Stderr, "failed to update admin password:", err)
		os.Exit(1)
	}
	if affected != 1 {
		fmt.Fprintln(os.Stderr, "expected to update 1 admin row, affected", affected, "- is this the controller's database?")
		os.Exit(1)
	}
	fmt.Println("Admin password updated.")
}

// openDB opens the same backend the controller uses (see package comment), so the reset can't hit the
// wrong store.
func openDB() (*gorm.DB, error) {
	var dialector gorm.Dialector
	switch config.GetDBDriver() {
	case "postgres":
		dialector = postgres.Open(config.GetPSQLConnection())
	case "sqlite":
		path := os.Getenv("DB_PATH")
		if path == "" {
			path = config.GetSQLitePath()
		}
		// Same DSN the backend uses, so opening while the controller runs (WAL) doesn't hit SQLITE_BUSY.
		dialector = glebarezsqlite.Open(db.SQLiteDSN(path))
	default:
		return nil, fmt.Errorf("unknown DB driver %q (expected \"sqlite\" or \"postgres\")", config.GetDBDriver())
	}
	return gorm.Open(dialector, &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
}

// resetAdminPassword writes hash to the "admin" user's password_hash, returning rows affected
// (1 = success).
func resetAdminPassword(gormDB *gorm.DB, hash string) (int64, error) {
	res := gormDB.Model(&types.User{}).Where("username = ?", db.AdminUsername).Update("password_hash", hash)
	return res.RowsAffected, res.Error
}
