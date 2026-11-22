package db

import (
	"path/filepath"
	"testing"

	glebarezsqlite "github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"controller/internal/types"
)

// legacyDB is a file DB with the current schema except the pieces that used
// to reference VLANs by VID, which the test recreates in their old shape.
func legacyDB(t *testing.T) (*gorm.DB, types.Group, types.Device) {
	t.Helper()
	gormDB, err := gorm.Open(glebarezsqlite.Open(SQLiteDSN(filepath.Join(t.TempDir(), "legacy.db"))),
		&gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := gormDB.AutoMigrate(&types.Device{}, &types.Group{}, &types.DeviceNetworkSettings{}, &types.DeviceVLANSettings{},
		&types.DeviceWirelessSettings{}, &types.DeviceWirelessWIFISettings{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	g := types.Group{PrettyName: "g"}
	if err := gormDB.Create(&g).Error; err != nil {
		t.Fatal(err)
	}
	d := types.Device{Name: "ap", ConnectID: "c1", ConnectKeyHash: "h", GroupID: g.ID}
	if err := gormDB.Create(&d).Error; err != nil {
		t.Fatal(err)
	}
	store := &DefaultDeviceNetworkSettingsStore{DB: gormDB}
	if _, err := store.UpsertNetworkSettings(g.ID, []types.DeviceVLANSettings{{UID: "a1", VID: 10}, {UID: "b2", VID: 20}}, nil); err != nil {
		t.Fatal(err)
	}
	return gormDB, g, d
}

func TestMigrateStaticIPsConvertsVIDsToUIDs(t *testing.T) {
	gormDB, _, d := legacyDB(t)
	if err := gormDB.Exec(`CREATE TABLE device_static_ips (
		id integer PRIMARY KEY, device_id integer NOT NULL, vid integer NOT NULL,
		address text NOT NULL, gateway text, dns text)`).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		vid     int
		address string
		dns     string
	}{
		{0, "192.168.1.5/24", `["1.1.1.1"]`}, // untagged
		{10, "10.0.10.5/24", `[]`},           // VLAN a1
		{99, "10.0.99.5/24", `[]`},           // matches no VLAN: dropped
	} {
		if err := gormDB.Exec(`INSERT INTO device_static_ips (device_id, vid, address, gateway, dns) VALUES (?, ?, ?, '', ?)`,
			d.ID, row.vid, row.address, row.dns).Error; err != nil {
			t.Fatal(err)
		}
	}

	if err := migrateStaticIPs(gormDB); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	ips, err := (&DefaultDeviceStaticIPStore{DB: gormDB}).ListStaticIPs(d.ID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	byUID := map[string]types.DeviceStaticIP{}
	for _, ip := range ips {
		byUID[ip.VLANUID] = ip
	}
	if len(byUID) != 2 {
		t.Fatalf("expected 2 converted rows (the unmatched VID dropped), got %+v", ips)
	}
	if got := byUID[types.UntaggedVLANUID]; got.Address != "192.168.1.5/24" || len(got.DNS) != 1 || got.DNS[0] != "1.1.1.1" {
		t.Errorf("untagged row wrong: %+v", got)
	}
	if got := byUID["a1"]; got.Address != "10.0.10.5/24" {
		t.Errorf("VLAN a1 row wrong: %+v", got)
	}
	if gormDB.Migrator().HasColumn(&types.DeviceStaticIP{}, "vid") {
		t.Errorf("the old vid column must be gone")
	}

	// Idempotent: a second run on the new schema changes nothing.
	if err := migrateStaticIPs(gormDB); err != nil {
		t.Fatalf("second run: %v", err)
	}
	if again, _ := (&DefaultDeviceStaticIPStore{DB: gormDB}).ListStaticIPs(d.ID); len(again) != 2 {
		t.Errorf("second run changed the rows: %+v", again)
	}
}

func TestMigrateStaticIPsOnFreshDBJustCreatesTheTable(t *testing.T) {
	gormDB, _, d := legacyDB(t)
	if err := migrateStaticIPs(gormDB); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if _, err := (&DefaultDeviceStaticIPStore{DB: gormDB}).ReplaceStaticIPs(d.ID, []types.DeviceStaticIP{{VLANUID: "a1", Address: "10.0.10.5/24"}}); err != nil {
		t.Fatalf("the new table must be usable: %v", err)
	}
}

func TestMigrateWifiVLANReferencesConvertsVIDsToUIDs(t *testing.T) {
	gormDB, g, _ := legacyDB(t)
	ws, err := (&DefaultDeviceWirelessSettingsStore{DB: gormDB}).UpsertWirelessSettings(g.ID, types.DeviceWirelessSettings{
		WIFIs: []types.DeviceWirelessWIFISettings{{UID: "w1", SSID: "guest"}, {UID: "w2", SSID: "gone"}, {UID: "w3", SSID: "main"}},
	})
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if err := gormDB.Exec(`ALTER TABLE device_wireless_wifi_settings ADD COLUMN network_vlan_vid integer`).Error; err != nil {
		t.Fatal(err)
	}
	for uid, vid := range map[string]int{"w1": 20, "w2": 99} { // w3: untagged, no reference
		if err := gormDB.Exec(`UPDATE device_wireless_wifi_settings SET network_vlan_vid = ? WHERE uid = ? AND device_wireless_settings_id = ?`,
			vid, uid, ws.ID).Error; err != nil {
			t.Fatal(err)
		}
	}

	if err := migrateWifiVLANReferences(gormDB); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	got, err := (&DefaultDeviceWirelessSettingsStore{DB: gormDB}).GetWirelessSettingsByGroup(g.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	byUID := map[string]types.DeviceWirelessWIFISettings{}
	for _, w := range got.WIFIs {
		byUID[w.UID] = w
	}
	if w := byUID["w1"]; w.NetworkVLANUID == nil || *w.NetworkVLANUID != "b2" {
		t.Errorf("w1 (VID 20) must point at uid b2, got %v", w.NetworkVLANUID)
	}
	if w := byUID["w2"]; w.NetworkVLANUID != nil {
		t.Errorf("w2 (unknown VID) can't be converted, got %v", *w.NetworkVLANUID)
	}
	if w := byUID["w3"]; w.NetworkVLANUID != nil {
		t.Errorf("w3 never referenced a VLAN, got %v", *w.NetworkVLANUID)
	}
	if gormDB.Migrator().HasColumn(&types.DeviceWirelessWIFISettings{}, "network_vlan_vid") {
		t.Errorf("the old network_vlan_vid column must be dropped")
	}
	if err := migrateWifiVLANReferences(gormDB); err != nil {
		t.Errorf("second run must be a no-op: %v", err)
	}
}
