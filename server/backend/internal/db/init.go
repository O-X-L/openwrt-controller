package db

import (
	"fmt"
	"log"
	"log/slog"
	"os"
	"time"

	glebarezsqlite "github.com/glebarez/sqlite"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"controller/internal/config"
	"controller/internal/types"
)

// InitDB opens the connection (Postgres or SQLite, see
// config.GetDBDriver) and ensures the schema is present via GORM's
// AutoMigrate - both backends are served by the exact same store code
// (store_device.go/store_task.go), only the dialector differs.
func InitDB() (*gorm.DB, error) {
	dialector, err := dialectorFor(config.GetDBDriver())
	if err != nil {
		return nil, err
	}

	// "record not found" is how the stores ask "is there one?" (a lookup that finds
	// nothing is an answer, not an error) - GORM's default logger would print each
	// one as a red error, e.g. a dozen of them on every first start.
	gormLogger := logger.New(log.New(os.Stderr, "", log.LstdFlags), logger.Config{
		SlowThreshold:             time.Second,
		LogLevel:                  logger.Warn,
		IgnoreRecordNotFoundError: true,
	})
	gormDB, err := gorm.Open(dialector, &gorm.Config{Logger: gormLogger})
	if err != nil {
		if config.GetDBDriver() == "sqlite" {
			return nil, fmt.Errorf(
				"DB-init: could not open the SQLite database at %q: %w (check that the directory exists and is writable by this process)",
				config.GetSQLitePath(), err,
			)
		}
		return nil, err
	}

	if err = gormDB.AutoMigrate(
		&types.Device{}, &types.Task{}, &types.RevokedCertificate{}, &types.Stat{}, &types.StatRollup{}, &types.Group{},
		&types.GeneralSettings{}, &types.GlobalSystemSettings{},
		&types.DeviceNetworkSettings{}, &types.DeviceVLANSettings{},
		&types.DeviceNetworkMAC{},
		&types.DeviceSystemSettings{},
		&types.DeviceSSHSettings{},
		&types.DeviceWirelessSettings{}, &types.DeviceWirelessWIFISettings{},
		&types.User{}, &types.APIToken{}, &types.Session{},
		&types.OnlineTransition{},
		&types.StatSawtooth{},
		&types.WifiClient{}, &types.WifiSSIDStat{},
		&types.FirmwareImage{}, &types.FirmwareDownloadToken{},
		&types.AgentRelease{},
		&types.DevicePackage{},
	); err != nil {
		return nil, fmt.Errorf("DB-init: failed to auto-migrate schema: %w", err)
	}

	// Separate steps: both convert rows that referenced VLANs by VID.
	if err = migrateStaticIPs(gormDB); err != nil {
		return nil, fmt.Errorf("DB-init: failed to migrate static IPs: %w", err)
	}
	if err = migrateWifiVLANReferences(gormDB); err != nil {
		return nil, fmt.Errorf("DB-init: failed to migrate wifi VLAN references: %w", err)
	}

	defaultGroup, err := seedDefaultGroups(gormDB)
	if err != nil {
		return nil, fmt.Errorf("DB-init: %w", err)
	}
	if err = seedInitialAdminPassword(gormDB); err != nil {
		return nil, fmt.Errorf("DB-init: %w", err)
	}
	// Backfills any device row that predates the group_id column (added a
	// default of 0 by AutoMigrate, see types.Device's GroupID doc comment -
	// 0 is never a real group ID) onto the default group.
	if err = gormDB.Model(&types.Device{}).Where("group_id = 0").Update("group_id", defaultGroup.ID).Error; err != nil {
		return nil, fmt.Errorf("DB-init: failed to backfill devices.group_id: %w", err)
	}

	slog.Info("database connection and schema verified", "driver", config.GetDBDriver())
	return gormDB, nil
}

func dialectorFor(driver string) (gorm.Dialector, error) {
	switch driver {
	case "sqlite":
		// Pragmas (FK enforcement, busy timeout, WAL): see SQLiteDSN.
		return glebarezsqlite.Open(SQLiteDSN(config.GetSQLitePath())), nil
	case "postgres":
		return postgres.Open(config.GetPSQLConnection()), nil
	default:
		return nil, fmt.Errorf("DB-init: unknown driver %q (expected \"sqlite\" or \"postgres\")", driver)
	}
}
