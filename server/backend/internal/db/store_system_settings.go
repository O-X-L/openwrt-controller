package db

import (
	"errors"
	"reflect"

	"gorm.io/gorm"

	"controller/internal/types"
)

type DefaultDeviceSystemSettingsStore struct {
	DB *gorm.DB
}

func (s *DefaultDeviceSystemSettingsStore) GetSystemSettingsByGroup(groupID int) (types.DeviceSystemSettings, error) {
	var ss types.DeviceSystemSettings
	if err := s.DB.Where("group_id = ?", groupID).First(&ss).Error; err != nil {
		return ss, translateNotFound(err)
	}
	return ss, nil
}

// systemSettingsIsEmpty reports whether fields overrides nothing at all -
// the "delete the row outright" case in UpsertSystemSettings, matching
// GeneralSettings' UpsertGeneralSettings (there, with only two fields, this
// check was just "both nil"; here, with many independent fields, it's
// spelled out field-by-field rather than via reflection, to keep a typo'd
// omission a compile error instead of a silent no-op).
func systemSettingsIsEmpty(f types.DeviceSystemSettings) bool {
	return f.Timezone == nil && f.TimezoneName == nil && f.URandomSeedFile == nil &&
		f.RequireConsoleLogin == nil && f.SyslogForwarding == nil && f.SyslogProtocol == nil &&
		f.SyslogServerIP == nil && f.SyslogServerPort == nil && f.SyslogPrefix == nil &&
		f.SyslogTCPTrailerNull == nil && f.LogLevelKernel == nil && f.LogLevelCron == nil &&
		f.Timeservers == nil
}

// UpsertSystemSettings is a full-replace, not a partial patch: an omitted
// field reverts to "inherit" (nil), never keeps its previous value -
// matching GeneralSettings' UpsertGeneralSettings. Only GroupID is read
// from the groupID argument; fields.ID/GroupID/CreatedAt/Group are ignored
// on input and set internally.
func (s *DefaultDeviceSystemSettingsStore) UpsertSystemSettings(groupID int, fields types.DeviceSystemSettings) (types.DeviceSystemSettings, error) {
	if systemSettingsIsEmpty(fields) {
		if err := s.DeleteSystemSettings(groupID); err != nil {
			return types.DeviceSystemSettings{}, err
		}
		return types.DeviceSystemSettings{GroupID: groupID}, nil
	}

	var existing types.DeviceSystemSettings
	err := s.DB.Where("group_id = ?", groupID).First(&existing).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		fields.ID = 0
		fields.GroupID = groupID
		if err := s.DB.Create(&fields).Error; err != nil {
			return types.DeviceSystemSettings{}, err
		}
		return fields, nil
	case err != nil:
		return types.DeviceSystemSettings{}, err
	}

	fields.ID = existing.ID
	fields.GroupID = groupID
	fields.CreatedAt = existing.CreatedAt
	if err := s.DB.Save(&fields).Error; err != nil {
		return types.DeviceSystemSettings{}, err
	}
	return fields, nil
}

// DeleteSystemSettings is idempotent - see GeneralSettings'
// DeleteGeneralSettings doc comment for why.
func (s *DefaultDeviceSystemSettingsStore) DeleteSystemSettings(groupID int) error {
	return s.DB.Where("group_id = ?", groupID).Delete(&types.DeviceSystemSettings{}).Error
}

// ResolveEffectiveSystemSettings walks groupID's ancestor chain (nearest
// first, see groupChainToRoot) and takes the first non-nil value found per
// field; whatever no group in the whole chain (including "global") sets
// falls back to that field's hardcoded fallback - a struct tag for every
// scalar field (see fallbackFor), a literal here for Timeservers, whose
// multi-value default doesn't fit a single tag.
func (s *DefaultDeviceSystemSettingsStore) ResolveEffectiveSystemSettings(groupID int) (types.EffectiveDeviceSystemSettings, error) {
	chain, err := groupChainToRoot(s.DB, groupID)
	if err != nil {
		return types.EffectiveDeviceSystemSettings{}, err
	}

	ids := make([]int, len(chain))
	for i, g := range chain {
		ids[i] = g.ID
	}
	var rows []types.DeviceSystemSettings
	if err := s.DB.Where("group_id IN ?", ids).Find(&rows).Error; err != nil {
		return types.EffectiveDeviceSystemSettings{}, err
	}
	byGroup := make(map[int]types.DeviceSystemSettings, len(rows))
	for _, r := range rows {
		byGroup[r.GroupID] = r
	}

	var timezone, timezoneName, urandomSeedFile, syslogProtocol, syslogServerIP, syslogPrefix *string
	var requireConsoleLogin, syslogForwarding, syslogTCPTrailerNull *bool
	var syslogServerPort, logLevelKernel, logLevelCron *int
	var timeservers []string
	for _, g := range chain { // nearest-first - first non-nil wins per field
		row, ok := byGroup[g.ID]
		if !ok {
			continue
		}
		if timezone == nil && row.Timezone != nil {
			timezone = row.Timezone
		}
		if timezoneName == nil && row.TimezoneName != nil {
			timezoneName = row.TimezoneName
		}
		if urandomSeedFile == nil && row.URandomSeedFile != nil {
			urandomSeedFile = row.URandomSeedFile
		}
		if requireConsoleLogin == nil && row.RequireConsoleLogin != nil {
			requireConsoleLogin = row.RequireConsoleLogin
		}
		if syslogForwarding == nil && row.SyslogForwarding != nil {
			syslogForwarding = row.SyslogForwarding
		}
		if syslogProtocol == nil && row.SyslogProtocol != nil {
			syslogProtocol = row.SyslogProtocol
		}
		if syslogServerIP == nil && row.SyslogServerIP != nil {
			syslogServerIP = row.SyslogServerIP
		}
		if syslogServerPort == nil && row.SyslogServerPort != nil {
			syslogServerPort = row.SyslogServerPort
		}
		if syslogPrefix == nil && row.SyslogPrefix != nil {
			syslogPrefix = row.SyslogPrefix
		}
		if syslogTCPTrailerNull == nil && row.SyslogTCPTrailerNull != nil {
			syslogTCPTrailerNull = row.SyslogTCPTrailerNull
		}
		if logLevelKernel == nil && row.LogLevelKernel != nil {
			logLevelKernel = row.LogLevelKernel
		}
		if logLevelCron == nil && row.LogLevelCron != nil {
			logLevelCron = row.LogLevelCron
		}
		if timeservers == nil && row.Timeservers != nil {
			timeservers = row.Timeservers
		}
	}

	effectiveType := reflect.TypeOf(types.EffectiveDeviceSystemSettings{})
	result := types.EffectiveDeviceSystemSettings{
		Timezone:             fallbackFor[string](effectiveType, "Timezone"),
		TimezoneName:         fallbackFor[string](effectiveType, "TimezoneName"),
		URandomSeedFile:      fallbackFor[string](effectiveType, "URandomSeedFile"),
		RequireConsoleLogin:  fallbackFor[bool](effectiveType, "RequireConsoleLogin"),
		SyslogForwarding:     fallbackFor[bool](effectiveType, "SyslogForwarding"),
		SyslogProtocol:       fallbackFor[string](effectiveType, "SyslogProtocol"),
		SyslogServerIP:       fallbackFor[string](effectiveType, "SyslogServerIP"),
		SyslogServerPort:     fallbackFor[int](effectiveType, "SyslogServerPort"),
		SyslogPrefix:         fallbackFor[string](effectiveType, "SyslogPrefix"),
		SyslogTCPTrailerNull: fallbackFor[bool](effectiveType, "SyslogTCPTrailerNull"),
		LogLevelKernel:       fallbackFor[int](effectiveType, "LogLevelKernel"),
		LogLevelCron:         fallbackFor[int](effectiveType, "LogLevelCron"),
		Timeservers: []string{
			"0.openwrt.pool.ntp.org", "1.openwrt.pool.ntp.org",
			"2.openwrt.pool.ntp.org", "3.openwrt.pool.ntp.org",
		},
	}
	if timezone != nil {
		result.Timezone = *timezone
	}
	if timezoneName != nil {
		result.TimezoneName = *timezoneName
	}
	if urandomSeedFile != nil {
		result.URandomSeedFile = *urandomSeedFile
	}
	if requireConsoleLogin != nil {
		result.RequireConsoleLogin = *requireConsoleLogin
	}
	if syslogForwarding != nil {
		result.SyslogForwarding = *syslogForwarding
	}
	if syslogProtocol != nil {
		result.SyslogProtocol = *syslogProtocol
	}
	if syslogServerIP != nil {
		result.SyslogServerIP = *syslogServerIP
	}
	if syslogServerPort != nil {
		result.SyslogServerPort = *syslogServerPort
	}
	if syslogPrefix != nil {
		result.SyslogPrefix = *syslogPrefix
	}
	if syslogTCPTrailerNull != nil {
		result.SyslogTCPTrailerNull = *syslogTCPTrailerNull
	}
	if logLevelKernel != nil {
		result.LogLevelKernel = *logLevelKernel
	}
	if logLevelCron != nil {
		result.LogLevelCron = *logLevelCron
	}
	if timeservers != nil {
		result.Timeservers = timeservers
	}
	return result, nil
}

// ResolveEffectiveSystemSettingsForDevice resolves via the device's own
// group_id, same convenience GeneralSettings' equivalent method provides.
func (s *DefaultDeviceSystemSettingsStore) ResolveEffectiveSystemSettingsForDevice(deviceID int) (types.EffectiveDeviceSystemSettings, error) {
	var d types.Device
	if err := s.DB.First(&d, deviceID).Error; err != nil {
		return types.EffectiveDeviceSystemSettings{}, translateNotFound(err)
	}
	return s.ResolveEffectiveSystemSettings(d.GroupID)
}
