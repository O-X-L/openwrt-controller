package db

import (
	"errors"
	"strings"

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
	return f.DeviceOnboardingPassphrase == nil && f.DeviceControllerEndpoint == nil && f.DeviceControllerPort == nil &&
		f.RepoMirror == nil && f.RepoURL == nil && f.RepoCAFile == nil && f.RepoSigningPubkeyB64 == nil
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
		RepoMirror:                 config.GetRepoMirror(),
		RepoURL:                    config.GetRepoURL(),
		RepoCAFile:                 config.GetRepoCertFile(),
		RepoSigningPubkeyB64:       config.GetRepoSigningPubkeyB64(),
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
	if !config.IsRepoMirrorSetViaEnv() && gs.RepoMirror != nil {
		result.RepoMirror = *gs.RepoMirror
	}
	if !config.IsRepoURLSetViaEnv() && gs.RepoURL != nil {
		result.RepoURL = *gs.RepoURL
	} else if !config.IsRepoURLSetViaEnv() {
		// No custom repo URL anywhere: derive the public-mirror base URL from
		// the (possibly DB-overridden) mirror, rather than config.GetRepoURL's
		// env/default mirror.
		result.RepoURL = config.RepoMirrorBaseURL(result.RepoMirror)
	}
	if !config.IsRepoCAFileSetViaEnv() && gs.RepoCAFile != nil {
		result.RepoCAFile = *gs.RepoCAFile
	}
	if !config.IsRepoSigningPubkeySetViaEnv() && gs.RepoSigningPubkeyB64 != nil {
		result.RepoSigningPubkeyB64 = *gs.RepoSigningPubkeyB64
	}
	return result, nil
}

// IsRepoURLConfigured reports whether the operator runs a custom/local apk
// repository: either OWC_REPO_URL is set in the environment, or a repo_url
// override is stored in the DB. When false, devices onboard from the public
// mirror and the controller's own repo listener (apiserver.ServeRepo) stays
// off - it is only needed to serve a self-hosted repository.
func IsRepoURLConfigured(store GlobalSystemSettingsStore) bool {
	if config.IsRepoURLSetViaEnv() {
		return true
	}
	gs, err := store.GetGlobalSystemSettings()
	if err != nil || gs.RepoURL == nil {
		return false
	}
	return strings.TrimSpace(*gs.RepoURL) != ""
}
