package db

import (
	"errors"
	"reflect"

	"gorm.io/gorm"

	"controller/internal/types"
)

type DefaultGeneralSettingsStore struct {
	DB *gorm.DB
}

func (s *DefaultGeneralSettingsStore) GetGeneralSettingsByGroup(groupID int) (types.GeneralSettings, error) {
	var gs types.GeneralSettings
	if err := s.DB.Where("group_id = ?", groupID).First(&gs).Error; err != nil {
		return gs, translateNotFound(err)
	}
	return gs, nil
}

// UpsertGeneralSettings is a full-replace, not a partial patch: whatever
// field isn't passed becomes un-overridden (nil), it's never left at its
// previous value - matching "every field is individually omittable." If
// both end up nil there's nothing left to override, so the row is deleted
// outright rather than kept around empty.
func (s *DefaultGeneralSettingsStore) UpsertGeneralSettings(groupID int, monitorIntervalSeconds, statsRetentionHours *int) (types.GeneralSettings, error) {
	if monitorIntervalSeconds == nil && statsRetentionHours == nil {
		if err := s.DeleteGeneralSettings(groupID); err != nil {
			return types.GeneralSettings{}, err
		}
		return types.GeneralSettings{GroupID: groupID}, nil
	}

	var existing types.GeneralSettings
	err := s.DB.Where("group_id = ?", groupID).First(&existing).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		gs := types.GeneralSettings{
			GroupID:                groupID,
			MonitorIntervalSeconds: monitorIntervalSeconds,
			StatsRetentionHours:    statsRetentionHours,
		}
		if err := s.DB.Create(&gs).Error; err != nil {
			return types.GeneralSettings{}, err
		}
		return gs, nil
	case err != nil:
		return types.GeneralSettings{}, err
	}

	existing.MonitorIntervalSeconds = monitorIntervalSeconds
	existing.StatsRetentionHours = statsRetentionHours
	if err := s.DB.Save(&existing).Error; err != nil {
		return types.GeneralSettings{}, err
	}
	return existing, nil
}

// DeleteGeneralSettings is idempotent - the goal is "ensure no overrides
// remain for this group," a state to reach, not "remove one specific
// known-existing resource" (unlike DeleteDevice/DeleteGroup), so it never
// errors on there being nothing to delete.
func (s *DefaultGeneralSettingsStore) DeleteGeneralSettings(groupID int) error {
	return s.DB.Where("group_id = ?", groupID).Delete(&types.GeneralSettings{}).Error
}

// ResolveEffectiveSettings walks groupID's ancestor chain (nearest first,
// see groupChainToRoot) and takes the first non-nil value found per field;
// whatever no group in the whole chain (including "global") set falls back
// to that field's hardcoded fallbackFor value.
func (s *DefaultGeneralSettingsStore) ResolveEffectiveSettings(groupID int) (types.EffectiveGeneralSettings, error) {
	chain, err := groupChainToRoot(s.DB, groupID)
	if err != nil {
		return types.EffectiveGeneralSettings{}, err
	}

	ids := make([]int, len(chain))
	for i, g := range chain {
		ids[i] = g.ID
	}
	var rows []types.GeneralSettings
	if err := s.DB.Where("group_id IN ?", ids).Find(&rows).Error; err != nil {
		return types.EffectiveGeneralSettings{}, err
	}
	byGroup := make(map[int]types.GeneralSettings, len(rows))
	for _, r := range rows {
		byGroup[r.GroupID] = r
	}

	var monitorInterval, statsRetention *int
	for _, g := range chain { // nearest-first - first non-nil wins per field
		row, ok := byGroup[g.ID]
		if !ok {
			continue
		}
		if monitorInterval == nil && row.MonitorIntervalSeconds != nil {
			monitorInterval = row.MonitorIntervalSeconds
		}
		if statsRetention == nil && row.StatsRetentionHours != nil {
			statsRetention = row.StatsRetentionHours
		}
	}

	effectiveType := reflect.TypeOf(types.EffectiveGeneralSettings{})
	result := types.EffectiveGeneralSettings{
		MonitorIntervalSeconds: fallbackFor[int](effectiveType, "MonitorIntervalSeconds"),
		StatsRetentionHours:    fallbackFor[int](effectiveType, "StatsRetentionHours"),
	}
	if monitorInterval != nil {
		result.MonitorIntervalSeconds = *monitorInterval
	}
	if statsRetention != nil {
		result.StatsRetentionHours = *statsRetention
	}
	return result, nil
}

// ResolveEffectiveSettingsForDevice resolves via the device's own
// group_id - the convenience the merged-settings API's "device" target
// needs (GET /api/settings/{kind}/device/{id}), and what a future
// scheduler-wiring pass would call per-device too.
func (s *DefaultGeneralSettingsStore) ResolveEffectiveSettingsForDevice(deviceID int) (types.EffectiveGeneralSettings, error) {
	var d types.Device
	if err := s.DB.First(&d, deviceID).Error; err != nil {
		return types.EffectiveGeneralSettings{}, translateNotFound(err)
	}
	return s.ResolveEffectiveSettings(d.GroupID)
}
