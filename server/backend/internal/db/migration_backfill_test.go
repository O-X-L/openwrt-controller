package db

import (
	"path/filepath"
	"testing"
	"time"

	glebarezsqlite "github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"controller/internal/types"
)

// legacyDevice mirrors types.Device exactly as it was before GroupID was
// added - migrated via GORM itself (not hand-written SQL) so its resulting
// table/index DDL matches what a real pre-existing installation's AutoMigrate
// would actually have produced, down to the same generated index names.
type legacyDevice struct {
	ID        int       `gorm:"column:id;primaryKey"`
	Name      string    `gorm:"column:name;not null"`
	ConnectID string    `gorm:"column:connect_id;uniqueIndex;not null"`
	CreatedAt time.Time `gorm:"column:created_at"`

	ConnectKeyHash string `gorm:"column:connect_key_hash;not null"`
	MACAddress     string `gorm:"column:mac_address;default:''"`

	LastHeartbeatAt     *time.Time `gorm:"column:last_heartbeat_at"`
	LastHeartbeatUptime int64      `gorm:"column:last_heartbeat_uptime;default:0"`
	LastHeartbeatMemRaw string     `gorm:"column:last_heartbeat_mem;default:''"`
}

func (legacyDevice) TableName() string { return "devices" }

// TestGroupIDBackfillOnPreExistingDevices simulates upgrading a database
// that predates the groups feature: an "devices" table with no group_id
// column at all, already holding a row. This is the exact risk flagged
// while planning this feature - GORM's AutoMigrate can add a NOT NULL
// column to a populated table only because types.Device.GroupID carries an
// explicit `default:0`, and InitDB's own backfill step (not AutoMigrate)
// is what turns that placeholder 0 into a real group ID afterward.
func TestGroupIDBackfillOnPreExistingDevices(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "legacy.db") + "?_pragma=foreign_keys(1)"
	gormDB, err := gorm.Open(glebarezsqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("failed to open test db: %v", err)
	}

	// The pre-groups schema, created by GORM itself (not hand-written SQL).
	if err := gormDB.AutoMigrate(&legacyDevice{}); err != nil {
		t.Fatalf("failed to create legacy devices table: %v", err)
	}
	if err := gormDB.Create(&legacyDevice{Name: "pre-existing-router", ConnectID: "legacy-connect-id", ConnectKeyHash: "hash"}).Error; err != nil {
		t.Fatalf("failed to seed legacy device row: %v", err)
	}

	// The same migration sequence InitDB runs: AutoMigrate (adds group_id
	// as NOT NULL DEFAULT 0 to the already-populated table), then seed,
	// then backfill.
	if err := gormDB.AutoMigrate(&types.Device{}, &types.Task{}, &types.RevokedCertificate{}, &types.Stat{}, &types.Group{}); err != nil {
		t.Fatalf("failed to auto-migrate: %v", err)
	}
	defaultGroup, err := seedDefaultGroups(gormDB)
	if err != nil {
		t.Fatalf("failed to seed default groups: %v", err)
	}
	if err := gormDB.Model(&types.Device{}).Where("group_id = 0").Update("group_id", defaultGroup.ID).Error; err != nil {
		t.Fatalf("failed to backfill: %v", err)
	}

	deviceStore := &DefaultDeviceStore{DB: gormDB}
	e, err := deviceStore.GetDeviceByConnectID("legacy-connect-id")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if e.GroupID != defaultGroup.ID {
		t.Errorf("expected the pre-existing device to be backfilled onto the default group (%d), got group_id=%d", defaultGroup.ID, e.GroupID)
	}
}
