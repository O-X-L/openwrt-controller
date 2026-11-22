// Command admin-password-reset resets the built-in "admin" user's password by
// writing a fresh Argon2 hash directly into the controller's database - no
// restart needed, since the backend reads password_hash from the DB on every
// login. It is the direct CLI counterpart to the OWC_INITIAL_ADMIN_PWD_HASH
// seeding flow (which only applies when the stored hash is empty).
//
// It targets whichever backend the controller itself is configured for:
//
//   - OWC_DB_DRIVER=postgres -> connects via OWC_PSQL_HOST/PORT/USER/PASSWORD/
//     DB/SSLMODE (the exact same DSN config.GetPSQLConnection builds).
//   - otherwise sqlite -> opens $DB_PATH (default /var/local/openwrt-controller/
//     controller_sqlite.db, docs_dev/Install.md's host bind-mount path) with the same
//     driver/pragmas the backend uses (db.SQLiteDSN).
//
// Normally invoked via scripts/admin-password-reset.sh (which prompts for the
// password with echo hidden and pipes it over stdin), but can be run directly
// too:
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

// openDB opens the same backend the controller is configured for (see the
// package doc comment) - so the reset can't point at the wrong store.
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
		// Same DSN the backend uses, so opening the DB while the controller is
		// running - and holding it in WAL mode - doesn't fail with SQLITE_BUSY.
		dialector = glebarezsqlite.Open(db.SQLiteDSN(path))
	default:
		return nil, fmt.Errorf("unknown DB driver %q (expected \"sqlite\" or \"postgres\")", config.GetDBDriver())
	}
	return gorm.Open(dialector, &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
}

// resetAdminPassword writes hash into the "admin" user's password_hash column
// and returns the number of rows it affected (1 = success).
func resetAdminPassword(gormDB *gorm.DB, hash string) (int64, error) {
	res := gormDB.Model(&types.User{}).Where("username = ?", db.AdminUsername).Update("password_hash", hash)
	return res.RowsAffected, res.Error
}
