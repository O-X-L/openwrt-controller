package db

import (
	"fmt"
	"sync/atomic"
	"testing"

	glebarezsqlite "github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"controller/internal/types"
)

// testDBCounter gives each newTestDB call a uniquely-named in-memory
// database - see newTestDB's doc comment for why.
var testDBCounter atomic.Int64

// newTestDB opens a real, throwaway, in-memory, auto-migrated SQLite GORM
// connection - real behavior against the same GORM code path production
// uses, not hand-predicted SQL via a mock driver. Logging is silenced since
// several tests deliberately exercise the "not found" path.
//
// In-memory rather than a temp file: ~110 tests each call this once, and a
// real on-disk file with SQLite's default synchronous journaling costs
// ~90ms/call in fsync overhead - in-memory cuts the package's runtime
// ~25-35x. "cache=shared" is required: without it each pooled connection
// would see its own private, unmigrated in-memory DB (a plain SQLite
// ":memory:" DB is scoped to the connection that created it).
// testDBCounter keeps each test's DB uniquely named.
func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	name := fmt.Sprintf("test%d", testDBCounter.Add(1))
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared&_pragma=foreign_keys(1)", name)
	gormDB, err := gorm.Open(glebarezsqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("failed to open test db: %v", err)
	}
	if err = gormDB.AutoMigrate(
		&types.Device{}, &types.Task{}, &types.RevokedCertificate{}, &types.Stat{}, &types.StatRollup{}, &types.Group{},
		&types.GeneralSettings{}, &types.GlobalSystemSettings{},
		&types.DeviceNetworkSettings{}, &types.DeviceVLANSettings{}, &types.DeviceStaticIP{},
		&types.DeviceNetworkMAC{},
		&types.DeviceSystemSettings{},
		&types.DeviceSSHSettings{},
		&types.DeviceWirelessSettings{}, &types.DeviceWirelessWIFISettings{},
		&types.User{}, &types.APIToken{}, &types.Session{},
		&types.OnlineTransition{},
		&types.FirmwareImage{}, &types.FirmwareDownloadToken{},
		&types.AgentRelease{},
		&types.DevicePackage{},
	); err != nil {
		t.Fatalf("failed to migrate test db: %v", err)
	}
	return gormDB
}

// newTestAuthStore opens a fresh test DB for AuthStore tests.
func newTestAuthStore(t *testing.T) *DefaultAuthStore {
	t.Helper()
	return &DefaultAuthStore{DB: newTestDB(t)}
}

// newTestDefaultGroupID seeds the standard global/default groups (mirroring
// InitDB's startup call) and returns the default group's ID, for tests that
// need a valid group_id to create an device with.
func newTestDefaultGroupID(t *testing.T, gormDB *gorm.DB) int {
	t.Helper()
	g, err := seedDefaultGroups(gormDB)
	if err != nil {
		t.Fatalf("failed to seed default group: %v", err)
	}
	return g.ID
}

// newTestGroupStore opens a fresh test DB with the standard global/default
// groups already seeded.
func newTestGroupStore(t *testing.T) *DefaultGroupStore {
	t.Helper()
	gormDB := newTestDB(t)
	if _, err := seedDefaultGroups(gormDB); err != nil {
		t.Fatalf("failed to seed default groups: %v", err)
	}
	return &DefaultGroupStore{DB: gormDB}
}

// newTestGeneralSettingsStore opens a fresh test DB (global/default groups
// already seeded) and returns both the settings store and a group store
// sharing the same connection, for tests that need to build out a group
// chain.
func newTestGeneralSettingsStore(t *testing.T) (*DefaultGeneralSettingsStore, *DefaultGroupStore) {
	t.Helper()
	gormDB := newTestDB(t)
	if _, err := seedDefaultGroups(gormDB); err != nil {
		t.Fatalf("failed to seed default groups: %v", err)
	}
	return &DefaultGeneralSettingsStore{DB: gormDB}, &DefaultGroupStore{DB: gormDB}
}

// newTestGlobalSystemSettingsStore opens a fresh test DB with no
// GlobalSystemSettings row - it need not exist at all until an operator
// overrides something (see ResolveEffectiveGlobalSystemSettings).
func newTestGlobalSystemSettingsStore(t *testing.T) *DefaultGlobalSystemSettingsStore {
	t.Helper()
	return &DefaultGlobalSystemSettingsStore{DB: newTestDB(t)}
}

// newTestNetworkSettingsStore mirrors newTestGeneralSettingsStore for
// DeviceNetworkSettings.
func newTestNetworkSettingsStore(t *testing.T) (*DefaultDeviceNetworkSettingsStore, *DefaultGroupStore) {
	t.Helper()
	gormDB := newTestDB(t)
	if _, err := seedDefaultGroups(gormDB); err != nil {
		t.Fatalf("failed to seed default groups: %v", err)
	}
	return &DefaultDeviceNetworkSettingsStore{DB: gormDB}, &DefaultGroupStore{DB: gormDB}
}

// newTestSystemSettingsStore mirrors newTestGeneralSettingsStore for
// DeviceSystemSettings.
func newTestSystemSettingsStore(t *testing.T) (*DefaultDeviceSystemSettingsStore, *DefaultGroupStore) {
	t.Helper()
	gormDB := newTestDB(t)
	if _, err := seedDefaultGroups(gormDB); err != nil {
		t.Fatalf("failed to seed default groups: %v", err)
	}
	return &DefaultDeviceSystemSettingsStore{DB: gormDB}, &DefaultGroupStore{DB: gormDB}
}

// newTestSSHSettingsStore mirrors newTestSystemSettingsStore for
// DeviceSSHSettings.
func newTestSSHSettingsStore(t *testing.T) (*DefaultDeviceSSHSettingsStore, *DefaultGroupStore) {
	t.Helper()
	gormDB := newTestDB(t)
	if _, err := seedDefaultGroups(gormDB); err != nil {
		t.Fatalf("failed to seed default groups: %v", err)
	}
	return &DefaultDeviceSSHSettingsStore{DB: gormDB}, &DefaultGroupStore{DB: gormDB}
}

// newTestWirelessSettingsStore mirrors newTestGeneralSettingsStore for
// DeviceWirelessSettings.
func newTestWirelessSettingsStore(t *testing.T) (*DefaultDeviceWirelessSettingsStore, *DefaultGroupStore) {
	t.Helper()
	gormDB := newTestDB(t)
	if _, err := seedDefaultGroups(gormDB); err != nil {
		t.Fatalf("failed to seed default groups: %v", err)
	}
	return &DefaultDeviceWirelessSettingsStore{DB: gormDB}, &DefaultGroupStore{DB: gormDB}
}
