package db

import (
	"errors"

	"gorm.io/gorm"

	"controller/internal/types"
)

type DefaultDeviceNetworkSettingsStore struct {
	DB *gorm.DB
}

func (s *DefaultDeviceNetworkSettingsStore) GetNetworkSettingsByGroup(groupID int) (types.DeviceNetworkSettings, error) {
	var ns types.DeviceNetworkSettings
	if err := s.DB.Preload("VLANs").Where("group_id = ?", groupID).First(&ns).Error; err != nil {
		return ns, translateNotFound(err)
	}
	if ns.VLANsInherit {
		ns.VLANs = nil
	}
	return ns, nil
}

// UpsertNetworkSettings is a full-replace, not a partial patch, matching
// GeneralSettings' UpsertGeneralSettings: a nil vlans list means "VLANs not
// overridden here, inherit" and a nil untaggedDHCP the same for that field;
// with both nil the whole row is deleted outright. A non-nil (possibly
// empty) vlans list always fully replaces whatever VLAN rows existed
// before, never merges with them.
func (s *DefaultDeviceNetworkSettingsStore) UpsertNetworkSettings(groupID int, vlans []types.DeviceVLANSettings, untaggedDHCP *bool) (types.DeviceNetworkSettings, error) {
	if vlans == nil && untaggedDHCP == nil {
		if err := s.DeleteNetworkSettings(groupID); err != nil {
			return types.DeviceNetworkSettings{}, err
		}
		return types.DeviceNetworkSettings{GroupID: groupID}, nil
	}

	var result types.DeviceNetworkSettings
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		var existing types.DeviceNetworkSettings
		err := tx.Where("group_id = ?", groupID).First(&existing).Error
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			existing = types.DeviceNetworkSettings{GroupID: groupID}
			existing.UntaggedDHCP = untaggedDHCP
			existing.VLANsInherit = vlans == nil
			if err := tx.Create(&existing).Error; err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			if err := tx.Where("device_network_settings_id = ?", existing.ID).Delete(&types.DeviceVLANSettings{}).Error; err != nil {
				return err
			}
			existing.UntaggedDHCP = untaggedDHCP
			existing.VLANsInherit = vlans == nil
			if err := tx.Save(&existing).Error; err != nil {
				return err
			}
		}

		for i := range vlans {
			vlans[i].ID = 0 // never trust a client-supplied ID on a full-replace insert
			vlans[i].DeviceNetworkSettingsID = existing.ID
		}
		if len(vlans) > 0 {
			if err := tx.Create(&vlans).Error; err != nil {
				return err
			}
		}

		existing.VLANs = vlans
		result = existing
		return nil
	})
	if err != nil {
		return types.DeviceNetworkSettings{}, err
	}
	return result, nil
}

// DeleteNetworkSettings is idempotent - see GeneralSettings'
// DeleteGeneralSettings doc comment for why. VLAN children cascade via the
// DB-level ON DELETE CASCADE constraint.
func (s *DefaultDeviceNetworkSettingsStore) DeleteNetworkSettings(groupID int) error {
	return s.DB.Where("group_id = ?", groupID).Delete(&types.DeviceNetworkSettings{}).Error
}

// ResolveEffectiveNetworkSettings walks groupID's ancestor chain (nearest
// first) and takes the first group whose VLANs list is non-nil - see
// groupChainToRoot and GeneralSettings' ResolveEffectiveSettings for the
// shared pattern this follows.
func (s *DefaultDeviceNetworkSettingsStore) ResolveEffectiveNetworkSettings(groupID int) (types.EffectiveDeviceNetworkSettings, error) {
	chain, err := groupChainToRoot(s.DB, groupID)
	if err != nil {
		return types.EffectiveDeviceNetworkSettings{}, err
	}

	ids := make([]int, len(chain))
	for i, g := range chain {
		ids[i] = g.ID
	}
	var rows []types.DeviceNetworkSettings
	if err := s.DB.Preload("VLANs").Where("group_id IN ?", ids).Find(&rows).Error; err != nil {
		return types.EffectiveDeviceNetworkSettings{}, err
	}
	byGroup := make(map[int]types.DeviceNetworkSettings, len(rows))
	for _, r := range rows {
		byGroup[r.GroupID] = r
	}

	// Nearest-first - the first row overriding each field wins, per field.
	result := types.EffectiveDeviceNetworkSettings{VLANs: []types.DeviceVLANSettings{}, UntaggedDHCP: true}
	vlansDone, untaggedDone := false, false
	for _, g := range chain {
		row, ok := byGroup[g.ID]
		if !ok {
			continue
		}
		if !vlansDone && !row.VLANsInherit {
			result.VLANs = row.VLANs
			vlansDone = true
		}
		if !untaggedDone && row.UntaggedDHCP != nil {
			result.UntaggedDHCP = *row.UntaggedDHCP
			untaggedDone = true
		}
	}
	return result, nil
}

// ResolveEffectiveNetworkSettingsForDevice resolves via the device's own
// group_id, same convenience GeneralSettings' equivalent method provides.
func (s *DefaultDeviceNetworkSettingsStore) ResolveEffectiveNetworkSettingsForDevice(deviceID int) (types.EffectiveDeviceNetworkSettings, error) {
	var d types.Device
	if err := s.DB.First(&d, deviceID).Error; err != nil {
		return types.EffectiveDeviceNetworkSettings{}, translateNotFound(err)
	}
	eff, err := s.ResolveEffectiveNetworkSettings(d.GroupID)
	if err != nil {
		return eff, err
	}
	var ips []types.DeviceStaticIP
	if err := s.DB.Where("device_id = ?", deviceID).Order("vlan_uid").Find(&ips).Error; err != nil {
		return eff, err
	}
	eff.StaticIPs = ips
	var macs []types.DeviceNetworkMAC
	if err := s.DB.Where("device_id = ?", deviceID).Order("vlan_uid").Find(&macs).Error; err != nil {
		return eff, err
	}
	eff.NetworkMACs = macs
	return eff, nil
}
