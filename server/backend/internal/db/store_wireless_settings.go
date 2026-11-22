package db

import (
	"errors"
	"reflect"

	"gorm.io/gorm"

	"controller/internal/types"
)

type DefaultDeviceWirelessSettingsStore struct {
	DB *gorm.DB
}

func (s *DefaultDeviceWirelessSettingsStore) GetWirelessSettingsByGroup(groupID int) (types.DeviceWirelessSettings, error) {
	var ws types.DeviceWirelessSettings
	if err := s.DB.Preload("WIFIs").Where("group_id = ?", groupID).First(&ws).Error; err != nil {
		return ws, translateNotFound(err)
	}
	if ws.WIFIsInherit {
		ws.WIFIs = nil
	}
	return ws, nil
}

// wirelessSettingsIsEmpty reports whether fields overrides nothing at all -
// see systemSettingsIsEmpty's doc comment for why this is spelled out
// field-by-field rather than via reflection.
func wirelessSettingsIsEmpty(f types.DeviceWirelessSettings) bool {
	return f.CountryCode == nil && f.LogLevel == nil &&
		f.Wifi2GDisabled == nil && f.Wifi2GHTMode == nil && f.Wifi2GChannels == nil &&
		f.Wifi5GDisabled == nil && f.Wifi5GHTMode == nil && f.Wifi5GChannels == nil &&
		f.Wifi6GDisabled == nil && f.Wifi6GHTMode == nil && f.Wifi6GChannels == nil &&
		f.UsteerEnabled == nil && f.UsteerLoadBalancingThreshold == nil && f.UsteerBandSteeringThreshold == nil &&
		f.UsteerRoamScanSNR == nil && f.UsteerRoamTriggerSNR == nil && f.UsteerSignalDiffThreshold == nil &&
		f.WIFIs == nil
}

// UpsertWirelessSettings is a full-replace, not a partial patch - see
// UpsertSystemSettings' doc comment for the scalar-field convention this
// follows, and UpsertNetworkSettings' for the WIFIs-list convention
// (nil = inherit, non-nil always fully replaces existing WIFI rows, never
// merges with them). Only GroupID is read from the groupID argument;
// fields.ID/GroupID/CreatedAt/Group are ignored on input and set
// internally.
func (s *DefaultDeviceWirelessSettingsStore) UpsertWirelessSettings(groupID int, fields types.DeviceWirelessSettings) (types.DeviceWirelessSettings, error) {
	if wirelessSettingsIsEmpty(fields) {
		if err := s.DeleteWirelessSettings(groupID); err != nil {
			return types.DeviceWirelessSettings{}, err
		}
		return types.DeviceWirelessSettings{GroupID: groupID}, nil
	}

	// Captured before fields.WIFIs is cleared below - inserted as its own
	// association once the parent row's ID is known, same as
	// UpsertNetworkSettings does for VLANs. A nil wifis here (this PUT
	// omitted "wifis" while setting some other field) still means "revert
	// to inherit," so existing children are always cleared on an update,
	// regardless of whether wifis itself is nil or holds a real list.
	wifis := fields.WIFIs
	fields.WIFIsInherit = wifis == nil

	var result types.DeviceWirelessSettings
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		var existing types.DeviceWirelessSettings
		err := tx.Where("group_id = ?", groupID).First(&existing).Error
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			fields.ID = 0
			fields.GroupID = groupID
			fields.WIFIs = nil
			if err := tx.Create(&fields).Error; err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			if err := tx.Where("device_wireless_settings_id = ?", existing.ID).Delete(&types.DeviceWirelessWIFISettings{}).Error; err != nil {
				return err
			}
			fields.ID = existing.ID
			fields.GroupID = groupID
			fields.CreatedAt = existing.CreatedAt
			fields.WIFIs = nil
			if err := tx.Save(&fields).Error; err != nil {
				return err
			}
		}

		for i := range wifis {
			wifis[i].ID = 0 // never trust a client-supplied ID on a full-replace insert
			wifis[i].DeviceWirelessSettingsID = fields.ID
		}
		if len(wifis) > 0 {
			if err := tx.Create(&wifis).Error; err != nil {
				return err
			}
		}
		fields.WIFIs = wifis
		result = fields
		return nil
	})
	if err != nil {
		return types.DeviceWirelessSettings{}, err
	}
	return result, nil
}

// DeleteWirelessSettings is idempotent - see GeneralSettings'
// DeleteGeneralSettings doc comment for why. WIFI children cascade via the
// DB-level ON DELETE CASCADE constraint.
func (s *DefaultDeviceWirelessSettingsStore) DeleteWirelessSettings(groupID int) error {
	return s.DB.Where("group_id = ?", groupID).Delete(&types.DeviceWirelessSettings{}).Error
}

// ResolveEffectiveWirelessSettings walks groupID's ancestor chain (nearest
// first, see groupChainToRoot) and takes the first non-nil value found per
// scalar field and the first non-nil WIFIs list - same pattern as
// ResolveEffectiveSystemSettings/ResolveEffectiveNetworkSettings.
func (s *DefaultDeviceWirelessSettingsStore) ResolveEffectiveWirelessSettings(groupID int) (types.EffectiveDeviceWirelessSettings, error) {
	chain, err := groupChainToRoot(s.DB, groupID)
	if err != nil {
		return types.EffectiveDeviceWirelessSettings{}, err
	}

	ids := make([]int, len(chain))
	for i, g := range chain {
		ids[i] = g.ID
	}
	var rows []types.DeviceWirelessSettings
	if err := s.DB.Preload("WIFIs").Where("group_id IN ?", ids).Find(&rows).Error; err != nil {
		return types.EffectiveDeviceWirelessSettings{}, err
	}
	byGroup := make(map[int]types.DeviceWirelessSettings, len(rows))
	for _, r := range rows {
		byGroup[r.GroupID] = r
	}

	var countryCode, wifi2GHTMode, wifi5GHTMode, wifi6GHTMode *string
	var logLevel *int
	var wifi2GDisabled, wifi5GDisabled, wifi6GDisabled *bool
	var wifi2GChannels, wifi5GChannels, wifi6GChannels []int
	var wifis []types.DeviceWirelessWIFISettings
	var usteerEnabled *bool
	var usteerLB, usteerBS, usteerScan, usteerTrigger, usteerDiff *int
	for _, g := range chain { // nearest-first - first non-nil wins per field
		row, ok := byGroup[g.ID]
		if !ok {
			continue
		}
		if countryCode == nil && row.CountryCode != nil {
			countryCode = row.CountryCode
		}
		if logLevel == nil && row.LogLevel != nil {
			logLevel = row.LogLevel
		}
		if wifi2GDisabled == nil && row.Wifi2GDisabled != nil {
			wifi2GDisabled = row.Wifi2GDisabled
		}
		if wifi2GHTMode == nil && row.Wifi2GHTMode != nil {
			wifi2GHTMode = row.Wifi2GHTMode
		}
		if wifi2GChannels == nil && row.Wifi2GChannels != nil {
			wifi2GChannels = row.Wifi2GChannels
		}
		if wifi5GDisabled == nil && row.Wifi5GDisabled != nil {
			wifi5GDisabled = row.Wifi5GDisabled
		}
		if wifi5GHTMode == nil && row.Wifi5GHTMode != nil {
			wifi5GHTMode = row.Wifi5GHTMode
		}
		if wifi5GChannels == nil && row.Wifi5GChannels != nil {
			wifi5GChannels = row.Wifi5GChannels
		}
		if wifi6GDisabled == nil && row.Wifi6GDisabled != nil {
			wifi6GDisabled = row.Wifi6GDisabled
		}
		if wifi6GHTMode == nil && row.Wifi6GHTMode != nil {
			wifi6GHTMode = row.Wifi6GHTMode
		}
		if wifi6GChannels == nil && row.Wifi6GChannels != nil {
			wifi6GChannels = row.Wifi6GChannels
		}
		if wifis == nil && !row.WIFIsInherit {
			wifis = row.WIFIs
		}
		if usteerEnabled == nil {
			usteerEnabled = row.UsteerEnabled
		}
		if usteerLB == nil {
			usteerLB = row.UsteerLoadBalancingThreshold
		}
		if usteerBS == nil {
			usteerBS = row.UsteerBandSteeringThreshold
		}
		if usteerScan == nil {
			usteerScan = row.UsteerRoamScanSNR
		}
		if usteerTrigger == nil {
			usteerTrigger = row.UsteerRoamTriggerSNR
		}
		if usteerDiff == nil {
			usteerDiff = row.UsteerSignalDiffThreshold
		}
	}

	effectiveType := reflect.TypeOf(types.EffectiveDeviceWirelessSettings{})
	result := types.EffectiveDeviceWirelessSettings{
		CountryCode:    fallbackFor[string](effectiveType, "CountryCode"),
		LogLevel:       fallbackFor[int](effectiveType, "LogLevel"),
		Wifi2GDisabled: fallbackFor[bool](effectiveType, "Wifi2GDisabled"),
		Wifi2GHTMode:   fallbackFor[string](effectiveType, "Wifi2GHTMode"),
		Wifi5GDisabled: fallbackFor[bool](effectiveType, "Wifi5GDisabled"),
		Wifi5GHTMode:   fallbackFor[string](effectiveType, "Wifi5GHTMode"),
		Wifi6GDisabled: fallbackFor[bool](effectiveType, "Wifi6GDisabled"),
		Wifi6GHTMode:   fallbackFor[string](effectiveType, "Wifi6GHTMode"),
		WIFIs:          []types.DeviceWirelessWIFISettings{},
		EffectiveUsteerSettings: types.EffectiveUsteerSettings{
			UsteerEnabled:                fallbackFor[bool](effectiveType, "UsteerEnabled"),
			UsteerLoadBalancingThreshold: fallbackFor[int](effectiveType, "UsteerLoadBalancingThreshold"),
			UsteerBandSteeringThreshold:  fallbackFor[int](effectiveType, "UsteerBandSteeringThreshold"),
			UsteerRoamScanSNR:            fallbackFor[int](effectiveType, "UsteerRoamScanSNR"),
			UsteerRoamTriggerSNR:         fallbackFor[int](effectiveType, "UsteerRoamTriggerSNR"),
			UsteerSignalDiffThreshold:    fallbackFor[int](effectiveType, "UsteerSignalDiffThreshold"),
		},
	}
	if usteerEnabled != nil {
		result.UsteerEnabled = *usteerEnabled
	}
	if usteerLB != nil {
		result.UsteerLoadBalancingThreshold = *usteerLB
	}
	if usteerBS != nil {
		result.UsteerBandSteeringThreshold = *usteerBS
	}
	if usteerScan != nil {
		result.UsteerRoamScanSNR = *usteerScan
	}
	if usteerTrigger != nil {
		result.UsteerRoamTriggerSNR = *usteerTrigger
	}
	if usteerDiff != nil {
		result.UsteerSignalDiffThreshold = *usteerDiff
	}
	if countryCode != nil {
		result.CountryCode = *countryCode
	}
	if logLevel != nil {
		result.LogLevel = *logLevel
	}
	if wifi2GDisabled != nil {
		result.Wifi2GDisabled = *wifi2GDisabled
	}
	if wifi2GHTMode != nil {
		result.Wifi2GHTMode = *wifi2GHTMode
	}
	result.Wifi2GChannels = wifi2GChannels
	if wifi5GDisabled != nil {
		result.Wifi5GDisabled = *wifi5GDisabled
	}
	if wifi5GHTMode != nil {
		result.Wifi5GHTMode = *wifi5GHTMode
	}
	result.Wifi5GChannels = wifi5GChannels
	if wifi6GDisabled != nil {
		result.Wifi6GDisabled = *wifi6GDisabled
	}
	if wifi6GHTMode != nil {
		result.Wifi6GHTMode = *wifi6GHTMode
	}
	result.Wifi6GChannels = wifi6GChannels
	if wifis != nil {
		result.WIFIs = wifis
	}
	return result, nil
}

// ResolveEffectiveWirelessSettingsForDevice resolves via the device's own
// group_id, same convenience GeneralSettings' equivalent method provides.
func (s *DefaultDeviceWirelessSettingsStore) ResolveEffectiveWirelessSettingsForDevice(deviceID int) (types.EffectiveDeviceWirelessSettings, error) {
	var d types.Device
	if err := s.DB.First(&d, deviceID).Error; err != nil {
		return types.EffectiveDeviceWirelessSettings{}, translateNotFound(err)
	}
	return s.ResolveEffectiveWirelessSettings(d.GroupID)
}
