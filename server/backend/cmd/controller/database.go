package main

import (
	"errors"
	"fmt"

	"gorm.io/gorm"

	"controller/internal/config"
	"controller/internal/db"
)

// initStore opens the DB (SQLite by default, Postgres opt-in - see config.GetDBDriver), seeds the
// admin user, and returns the wired *db.DataStore plus a close func. The no-admin-password/bad-hash
// cases get actionable messages (db's sentinel errors), not a generic "init failed".
func initStore() (*db.DataStore, func(), error) {
	gormDB, err := db.InitDB()
	switch {
	case errors.Is(err, db.ErrNoInitialAdminPassword):
		return nil, nil, fmt.Errorf(
			"no user exists yet and %s is not set - generate a hash for your admin password (scripts/hash-password.sh) and pass it as %s on first startup; this is a one-time bootstrap step, further users are created via POST /api/users once logged in",
			config.ENV_INITIAL_ADMIN_PWD_HASH, config.ENV_INITIAL_ADMIN_PWD_HASH,
		)
	case errors.Is(err, db.ErrInvalidInitialAdminPassword):
		return nil, nil, fmt.Errorf("%s must be a valid argon2 password hash (generate one with scripts/hash-password.sh)", config.ENV_INITIAL_ADMIN_PWD_HASH)
	case err != nil:
		return nil, nil, fmt.Errorf("database initialization failed: %w", err)
	}

	sqlDB, err := gormDB.DB()
	if err != nil {
		return nil, nil, fmt.Errorf("failed to access underlying DB connection: %w", err)
	}

	return newDataStore(gormDB), func() { _ = sqlDB.Close() }, nil
}

// newDataStore wires every store onto the shared *gorm.DB. internal/types doubles as the GORM models,
// so it's one struct literal, driver-agnostic (see internal/db's package doc).
func newDataStore(gormDB *gorm.DB) *db.DataStore {
	return &db.DataStore{
		Device:               &db.DefaultDeviceStore{DB: gormDB},
		Task:                 &db.DefaultTaskStore{DB: gormDB},
		Stat:                 &db.DefaultStatStore{DB: gormDB},
		StatRollup:           &db.DefaultStatRollupStore{DB: gormDB},
		Group:                &db.DefaultGroupStore{DB: gormDB},
		GeneralSettings:      &db.DefaultGeneralSettingsStore{DB: gormDB},
		GlobalSystemSettings: &db.DefaultGlobalSystemSettingsStore{DB: gormDB},
		NetworkSettings:      &db.DefaultDeviceNetworkSettingsStore{DB: gormDB},
		StaticIPs:            &db.DefaultDeviceStaticIPStore{DB: gormDB},
		NetworkMACs:          &db.DefaultDeviceNetworkMACStore{DB: gormDB},
		SystemSettings:       &db.DefaultDeviceSystemSettingsStore{DB: gormDB},
		SSHSettings:          &db.DefaultDeviceSSHSettingsStore{DB: gormDB},
		WirelessSettings:     &db.DefaultDeviceWirelessSettingsStore{DB: gormDB},
		Auth:                 &db.DefaultAuthStore{DB: gormDB},
		OnlineTransition:     &db.DefaultOnlineTransitionStore{DB: gormDB},
		Sawtooth:             &db.DefaultSawtoothStore{DB: gormDB},
		WifiClient:           &db.DefaultWifiClientStore{DB: gormDB},
		WifiSSIDStat:         &db.DefaultWifiSSIDStatStore{DB: gormDB},
		FirmwareImage:        &db.DefaultFirmwareImageStore{DB: gormDB},
		AgentRelease:         &db.DefaultAgentReleaseStore{DB: gormDB},
		Packages:             &db.DefaultDevicePackageStore{DB: gormDB},
	}
}
