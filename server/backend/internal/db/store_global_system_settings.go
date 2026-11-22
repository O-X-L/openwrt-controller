package db

import (
	"errors"

	"gorm.io/gorm"

	"controller/internal/config"
	"controller/internal/types"
)

// globalSystemSettingsID is the fixed primary key of the one-and-only
// GlobalSystemSettings row - see types.GlobalSystemSettings' doc comment
// for why this is a singleton rather than a per-group settings kind.
const globalSystemSettingsID = 1

type DefaultGlobalSystemSettingsStore struct {
	DB *gorm.DB
}

func (s *DefaultGlobalSystemSettingsStore) GetGlobalSystemSettings() (types.GlobalSystemSettings, error) {
	var gs types.GlobalSystemSettings
	if err := s.DB.First(&gs, globalSystemSettingsID).Error; err != nil {
		return gs, translateNotFound(err)
	}
	return gs, nil
}

// globalSystemSettingsIsEmpty reports whether fields overrides nothing at
// all - mirrors systemSettingsIsEmpty (DeviceSystemSettings): the "delete
// the row outright" case in UpsertGlobalSystemSettings, since a row with
// every field nil carries no information a missing row doesn't already.
func globalSystemSettingsIsEmpty(f types.GlobalSystemSettings) bool {
	return f.DeviceOnboardingPassphrase == nil && f.DeviceControllerEndpoint == nil && f.DeviceControllerPort == nil
}

// UpsertGlobalSystemSettings is a full-replace, not a partial patch - an
// omitted field reverts to nil (fall back to the env var), never keeps
// whatever it was before - matching every other settings kind's
// UpsertXSettings. id is always globalSystemSettingsID, never taken from
// fields.
//
// Explicitly branches Create/Update (rather than a single gorm.Save) since
// Save on a struct with a non-zero primary key always issues an UPDATE,
// never an INSERT - it would silently affect zero rows instead of creating
// one the first time this is called before any row exists.
func (s *DefaultGlobalSystemSettingsStore) UpsertGlobalSystemSettings(fields types.GlobalSystemSettings) (types.GlobalSystemSettings, error) {
	if globalSystemSettingsIsEmpty(fields) {
		if err := s.DeleteGlobalSystemSettings(); err != nil {
			return types.GlobalSystemSettings{}, err
		}
		return types.GlobalSystemSettings{}, nil
	}
	fields.ID = globalSystemSettingsID

	var existing types.GlobalSystemSettings
	err := s.DB.First(&existing, globalSystemSettingsID).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		if err := s.DB.Create(&fields).Error; err != nil {
			return types.GlobalSystemSettings{}, err
		}
		return fields, nil
	case err != nil:
		return types.GlobalSystemSettings{}, err
	}

	fields.CreatedAt = existing.CreatedAt
	if err := s.DB.Save(&fields).Error; err != nil {
		return types.GlobalSystemSettings{}, err
	}
	return fields, nil
}

// DeleteGlobalSystemSettings is idempotent - see GeneralSettings'
// DeleteGeneralSettings doc comment for why.
func (s *DefaultGlobalSystemSettingsStore) DeleteGlobalSystemSettings() error {
	return s.DB.Delete(&types.GlobalSystemSettings{}, globalSystemSettingsID).Error
}

// ResolveEffectiveGlobalSystemSettings resolves every field: the env var
// wins whenever the operator actually configured it (config.
// IsDeviceControllerEndpointSetViaEnv/PortSetViaEnv/
// IsDeviceOnboardingPassphraseSetViaEnv - deliberately distinct from
// "GetDeviceControllerEndpoint/Port returned a non-empty value", since
// those always return *something*, a hardcoded default included); only
// when the env var isn't actually set does a DB override apply
// (GetGlobalSystemSettings returning ErrNotFound is treated exactly like an
// all-nil row, not an error - there need not be a row at all); failing
// both, the hardcoded default (config.GetDeviceControllerEndpoint/Port's
// own fallback) applies. This is the reverse of every other settings
// kind's own env-var fallback (env overrides DB here, not the other way
// around) - deliberate: an env var is deployment-level configuration the
// operator controls directly, so it should never be silently shadowed by a
// leftover WebUI-set DB override (see settings.HandleGlobalSystemGet's
// `*_env_set` fields, which lock the WebUI's own inputs read-only for
// exactly this reason).
func (s *DefaultGlobalSystemSettingsStore) ResolveEffectiveGlobalSystemSettings() (types.EffectiveGlobalSystemSettings, error) {
	gs, err := s.GetGlobalSystemSettings()
	if err != nil && !errors.Is(err, ErrNotFound) {
		return types.EffectiveGlobalSystemSettings{}, err
	}

	result := types.EffectiveGlobalSystemSettings{
		DeviceOnboardingPassphrase: config.GetDeviceOnboardingPassphrase(),
		DeviceControllerEndpoint:   config.GetDeviceControllerEndpoint(),
		DeviceControllerPort:       config.GetDeviceControllerPort(),
	}
	if !config.IsDeviceOnboardingPassphraseSetViaEnv() && gs.DeviceOnboardingPassphrase != nil {
		result.DeviceOnboardingPassphrase = *gs.DeviceOnboardingPassphrase
	}
	if !config.IsDeviceControllerEndpointSetViaEnv() && gs.DeviceControllerEndpoint != nil {
		result.DeviceControllerEndpoint = *gs.DeviceControllerEndpoint
	}
	if !config.IsDeviceControllerPortSetViaEnv() && gs.DeviceControllerPort != nil {
		result.DeviceControllerPort = *gs.DeviceControllerPort
	}
	return result, nil
}
