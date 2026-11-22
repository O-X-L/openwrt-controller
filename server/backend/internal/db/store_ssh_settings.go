package db

import (
	"errors"
	"reflect"

	"gorm.io/gorm"

	"controller/internal/types"
)

type DefaultDeviceSSHSettingsStore struct {
	DB *gorm.DB
}

func (s *DefaultDeviceSSHSettingsStore) GetSSHSettingsByGroup(groupID int) (types.DeviceSSHSettings, error) {
	var ss types.DeviceSSHSettings
	if err := s.DB.Where("group_id = ?", groupID).First(&ss).Error; err != nil {
		return ss, translateNotFound(err)
	}
	return ss, nil
}

// sshSettingsIsEmpty mirrors systemSettingsIsEmpty.
func sshSettingsIsEmpty(f types.DeviceSSHSettings) bool {
	return f.Enabled == nil && f.Port == nil && f.PasswordAuth == nil && f.RootPasswordAuth == nil &&
		f.AuthorizedKeys == nil
}

// UpsertSSHSettings is a full-replace - see UpsertSystemSettings.
func (s *DefaultDeviceSSHSettingsStore) UpsertSSHSettings(groupID int, fields types.DeviceSSHSettings) (types.DeviceSSHSettings, error) {
	if sshSettingsIsEmpty(fields) {
		if err := s.DeleteSSHSettings(groupID); err != nil {
			return types.DeviceSSHSettings{}, err
		}
		return types.DeviceSSHSettings{GroupID: groupID}, nil
	}

	var existing types.DeviceSSHSettings
	err := s.DB.Where("group_id = ?", groupID).First(&existing).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		fields.ID = 0
		fields.GroupID = groupID
		if err := s.DB.Create(&fields).Error; err != nil {
			return types.DeviceSSHSettings{}, err
		}
		return fields, nil
	case err != nil:
		return types.DeviceSSHSettings{}, err
	}

	fields.ID = existing.ID
	fields.GroupID = groupID
	fields.CreatedAt = existing.CreatedAt
	if err := s.DB.Save(&fields).Error; err != nil {
		return types.DeviceSSHSettings{}, err
	}
	return fields, nil
}

// DeleteSSHSettings is idempotent - see DeleteSystemSettings.
func (s *DefaultDeviceSSHSettingsStore) DeleteSSHSettings(groupID int) error {
	return s.DB.Where("group_id = ?", groupID).Delete(&types.DeviceSSHSettings{}).Error
}

// ResolveEffectiveSSHSettings walks groupID's ancestor chain nearest-first,
// like ResolveEffectiveSystemSettings. AuthorizedKeys has no fallback: when no
// group sets it, it stays nil (the file is not managed).
func (s *DefaultDeviceSSHSettingsStore) ResolveEffectiveSSHSettings(groupID int) (types.EffectiveDeviceSSHSettings, error) {
	chain, err := groupChainToRoot(s.DB, groupID)
	if err != nil {
		return types.EffectiveDeviceSSHSettings{}, err
	}

	ids := make([]int, len(chain))
	for i, g := range chain {
		ids[i] = g.ID
	}
	var rows []types.DeviceSSHSettings
	if err := s.DB.Where("group_id IN ?", ids).Find(&rows).Error; err != nil {
		return types.EffectiveDeviceSSHSettings{}, err
	}
	byGroup := make(map[int]types.DeviceSSHSettings, len(rows))
	for _, r := range rows {
		byGroup[r.GroupID] = r
	}

	var enabled, passwordAuth, rootPasswordAuth *bool
	var port *int
	var authorizedKeys []string
	for _, g := range chain { // nearest-first - first non-nil wins per field
		row, ok := byGroup[g.ID]
		if !ok {
			continue
		}
		if enabled == nil && row.Enabled != nil {
			enabled = row.Enabled
		}
		if port == nil && row.Port != nil {
			port = row.Port
		}
		if passwordAuth == nil && row.PasswordAuth != nil {
			passwordAuth = row.PasswordAuth
		}
		if rootPasswordAuth == nil && row.RootPasswordAuth != nil {
			rootPasswordAuth = row.RootPasswordAuth
		}
		if authorizedKeys == nil && row.AuthorizedKeys != nil {
			authorizedKeys = row.AuthorizedKeys
		}
	}

	effectiveType := reflect.TypeOf(types.EffectiveDeviceSSHSettings{})
	result := types.EffectiveDeviceSSHSettings{
		Enabled:          fallbackFor[bool](effectiveType, "Enabled"),
		Port:             fallbackFor[int](effectiveType, "Port"),
		PasswordAuth:     fallbackFor[bool](effectiveType, "PasswordAuth"),
		RootPasswordAuth: fallbackFor[bool](effectiveType, "RootPasswordAuth"),
		AuthorizedKeys:   authorizedKeys,
	}
	if enabled != nil {
		result.Enabled = *enabled
	}
	if port != nil {
		result.Port = *port
	}
	if passwordAuth != nil {
		result.PasswordAuth = *passwordAuth
	}
	if rootPasswordAuth != nil {
		result.RootPasswordAuth = *rootPasswordAuth
	}
	return result, nil
}

// ResolveEffectiveSSHSettingsForDevice resolves via the device's own group_id.
func (s *DefaultDeviceSSHSettingsStore) ResolveEffectiveSSHSettingsForDevice(deviceID int) (types.EffectiveDeviceSSHSettings, error) {
	var d types.Device
	if err := s.DB.First(&d, deviceID).Error; err != nil {
		return types.EffectiveDeviceSSHSettings{}, translateNotFound(err)
	}
	return s.ResolveEffectiveSSHSettings(d.GroupID)
}
