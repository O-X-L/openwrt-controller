package db

import (
	"log/slog"

	"gorm.io/gorm"

	"controller/internal/types"
)

// VLANs used to be referenced by VID (device static IPs, wifi entries);
// they are referenced by uid now, so changing a VLAN's ID can't orphan the
// references. These two steps convert rows written before that, resolving
// each VID through the VLAN list that was effective for the referencing
// device's / group's group at migration time. A VID that matches no VLAN
// can't be converted and is dropped (logged).

type legacyStaticIP struct {
	DeviceID int      `gorm:"column:device_id"`
	VID      int      `gorm:"column:vid"`
	Address  string   `gorm:"column:address"`
	Gateway  string   `gorm:"column:gateway"`
	DNS      []string `gorm:"column:dns;serializer:json"`
}

// vidToUID returns, per group, the effective VLANs' uid by VID.
type vidToUID struct {
	tx    *gorm.DB
	cache map[int]map[int]string
}

func newVIDToUID(tx *gorm.DB) *vidToUID {
	return &vidToUID{tx: tx, cache: map[int]map[int]string{}}
}

func (r *vidToUID) lookup(groupID, vid int) (string, bool, error) {
	byVID, ok := r.cache[groupID]
	if !ok {
		eff, err := (&DefaultDeviceNetworkSettingsStore{DB: r.tx}).ResolveEffectiveNetworkSettings(groupID)
		if err != nil {
			return "", false, err
		}
		byVID = make(map[int]string, len(eff.VLANs))
		for _, v := range eff.VLANs {
			byVID[v.VID] = v.UID
		}
		r.cache[groupID] = byVID
	}
	uid, ok := byVID[vid]
	return uid, ok, nil
}

// migrateStaticIPs creates the device_static_ips table, converting an old
// vid-based one (vid 0 = untagged) in the same transaction.
func migrateStaticIPs(gormDB *gorm.DB) error {
	return gormDB.Transaction(func(tx *gorm.DB) error {
		m := tx.Migrator()

		var legacy []legacyStaticIP
		if m.HasTable(&types.DeviceStaticIP{}) && m.HasColumn(&types.DeviceStaticIP{}, "vid") {
			if err := tx.Table("device_static_ips").Find(&legacy).Error; err != nil {
				return err
			}
			if err := m.DropTable(&types.DeviceStaticIP{}); err != nil {
				return err
			}
		}
		if err := m.AutoMigrate(&types.DeviceStaticIP{}); err != nil {
			return err
		}
		if len(legacy) == 0 {
			return nil
		}

		var devices []types.Device
		if err := tx.Select("id", "group_id").Find(&devices).Error; err != nil {
			return err
		}
		groupOf := make(map[int]int, len(devices))
		for _, d := range devices {
			groupOf[d.ID] = d.GroupID
		}

		resolver := newVIDToUID(tx)
		converted, dropped := 0, 0
		for _, old := range legacy {
			uid := types.UntaggedVLANUID
			if old.VID != 0 {
				var ok bool
				var err error
				uid, ok, err = resolver.lookup(groupOf[old.DeviceID], old.VID)
				if err != nil {
					return err
				}
				if !ok {
					dropped++
					slog.Warn("DB-migration: dropping a static IP whose VLAN no longer exists", "device_id", old.DeviceID, "vid", old.VID)
					continue
				}
			}
			row := types.DeviceStaticIP{DeviceID: old.DeviceID, VLANUID: uid, Address: old.Address, Gateway: old.Gateway, DNS: old.DNS}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
			converted++
		}
		slog.Info("DB-migration: static IPs now reference VLANs by uid", "converted", converted, "dropped", dropped)
		return nil
	})
}

// migrateWifiVLANReferences fills network_vlan_uid from the old
// network_vlan_vid column (added next to it by AutoMigrate) and drops the
// old column.
func migrateWifiVLANReferences(gormDB *gorm.DB) error {
	if !gormDB.Migrator().HasColumn(&types.DeviceWirelessWIFISettings{}, "network_vlan_vid") {
		return nil
	}
	return gormDB.Transaction(func(tx *gorm.DB) error {
		type legacyWifi struct {
			ID                       int  `gorm:"column:id"`
			DeviceWirelessSettingsID int  `gorm:"column:device_wireless_settings_id"`
			NetworkVLANVID           *int `gorm:"column:network_vlan_vid"`
		}
		var rows []legacyWifi
		if err := tx.Table("device_wireless_wifi_settings").
			Where("network_vlan_vid IS NOT NULL AND network_vlan_uid IS NULL").
			Find(&rows).Error; err != nil {
			return err
		}

		var parents []types.DeviceWirelessSettings
		if err := tx.Select("id", "group_id").Find(&parents).Error; err != nil {
			return err
		}
		groupOf := make(map[int]int, len(parents))
		for _, p := range parents {
			groupOf[p.ID] = p.GroupID
		}

		resolver := newVIDToUID(tx)
		converted, unmatched := 0, 0
		for _, r := range rows {
			uid, ok, err := resolver.lookup(groupOf[r.DeviceWirelessSettingsID], *r.NetworkVLANVID)
			if err != nil {
				return err
			}
			if !ok {
				unmatched++
				slog.Warn("DB-migration: a wifi references a VLAN that no longer exists - it has to be pointed at one again", "wifi_row", r.ID, "vid", *r.NetworkVLANVID)
				continue
			}
			if err := tx.Table("device_wireless_wifi_settings").Where("id = ?", r.ID).Update("network_vlan_uid", uid).Error; err != nil {
				return err
			}
			converted++
		}
		slog.Info("DB-migration: wifi entries now reference VLANs by uid", "converted", converted, "unmatched", unmatched)

		// Best effort - an unused nullable column is harmless.
		if err := tx.Exec("ALTER TABLE device_wireless_wifi_settings DROP COLUMN network_vlan_vid").Error; err != nil {
			slog.Warn("DB-migration: could not drop the old network_vlan_vid column", "error", err)
		}
		return nil
	})
}
