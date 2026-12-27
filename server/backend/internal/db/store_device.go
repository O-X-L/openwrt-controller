package db

import (
	"errors"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"controller/internal/types"
)

var ErrNotFound = errors.New("not found")

type DefaultDeviceStore struct {
	DB *gorm.DB
}

func (s *DefaultDeviceStore) AddDevice(name, connectID, connectKeyHash string, groupID int) (types.Device, error) {
	e := types.Device{Name: name, ConnectID: connectID, ConnectKeyHash: connectKeyHash, GroupID: groupID}
	if err := s.DB.Create(&e).Error; err != nil {
		return types.Device{}, err
	}
	return e, nil
}

func (s *DefaultDeviceStore) GetDeviceByID(id int) (types.Device, error) {
	var e types.Device
	if err := s.DB.First(&e, id).Error; err != nil {
		return e, translateNotFound(err)
	}
	return e, nil
}

func (s *DefaultDeviceStore) GetDeviceByConnectID(connectID string) (types.Device, error) {
	var e types.Device
	if err := s.DB.Where("connect_id = ?", connectID).First(&e).Error; err != nil {
		return e, translateNotFound(err)
	}
	return e, nil
}

func (s *DefaultDeviceStore) GetDeviceConnectKeyHash(connectID string) (string, error) {
	var e types.Device
	if err := s.DB.Select("connect_key_hash").Where("connect_id = ?", connectID).First(&e).Error; err != nil {
		return "", translateNotFound(err)
	}
	return e.ConnectKeyHash, nil
}

func (s *DefaultDeviceStore) ListDevices() ([]types.Device, error) {
	devices := []types.Device{}
	if err := s.DB.Order("id ASC").Find(&devices).Error; err != nil {
		return nil, err
	}
	return devices, nil
}

// ListDeviceModels returns the distinct hardware-model strings onboarded
// devices have linked (sorted), excluding devices still unmanaged (no model).
// The WebUI's firmware registry offers exactly these models, so it never
// proposes an image for a model the operator doesn't actually run.
func (s *DefaultDeviceStore) ListDeviceModels() ([]string, error) {
	models := []string{}
	if err := s.DB.Model(&types.Device{}).
		Where("model IS NOT NULL AND model <> ''").
		Order("model").
		Pluck("DISTINCT model", &models).Error; err != nil {
		return nil, err
	}
	return models, nil
}

// ListDevicesByGroups returns every device belonging to any of groupIDs -
// callers resolve which IDs they mean first (a direct group, or a whole
// subtree via ListDescendantGroupIDs); this method stays ignorant of the
// group-tree structure.
func (s *DefaultDeviceStore) ListDevicesByGroups(groupIDs []int) ([]types.Device, error) {
	devices := []types.Device{}
	if err := s.DB.Where("group_id IN ?", groupIDs).Order("id ASC").Find(&devices).Error; err != nil {
		return nil, err
	}
	return devices, nil
}

// DeleteDevice deletes a device and permanently revokes its client-certificate
// in the same transaction: the revocation record (types.RevokedCertificate,
// checked at the TLS handshake by internal/mqttservice's VerifyPeerCertificate
// hook) must never be written without the device being deleted, or vice versa.
func (s *DefaultDeviceStore) DeleteDevice(id int) error {
	return s.DB.Transaction(func(tx *gorm.DB) error {
		var e types.Device
		if err := tx.First(&e, id).Error; err != nil {
			return translateNotFound(err)
		}

		revoked := types.RevokedCertificate{ConnectID: e.ConnectID, RevokedAt: time.Now()}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&revoked).Error; err != nil {
			return err
		}

		res := tx.Delete(&types.Device{}, id)
		if res.Error != nil {
			return res.Error
		}
		return checkAffected(res.RowsAffected)
	})
}

// IsCertRevoked reports whether connectID's client-certificate was revoked
// by a past DeleteDevice call. Looked up independently of the devices
// table on purpose - the whole point is that this keeps answering "yes"
// even after the device row itself is long gone.
func (s *DefaultDeviceStore) IsCertRevoked(connectID string) (bool, error) {
	var count int64
	if err := s.DB.Model(&types.RevokedCertificate{}).Where("connect_id = ?", connectID).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// UpdateDeviceHeartbeat normalizes at to UTC before storing - same SQLite
// TEXT-comparison caveat as DefaultStatStore.AddStat's doc comment, needed
// because ListStaleOnlineDevices compares this column against a UTC cutoff.
func (s *DefaultDeviceStore) UpdateDeviceHeartbeat(connectID string, uptime int64, memRaw string, at time.Time) error {
	res := s.DB.Model(&types.Device{}).Where("connect_id = ?", connectID).Updates(map[string]any{
		"last_heartbeat_at":     at.UTC(),
		"last_heartbeat_uptime": uptime,
		"last_heartbeat_mem":    memRaw,
	})
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

// UpdateDeviceLastConfigUpdate records a successful config update and the
// fingerprint of its files. at is normalized to UTC for the same SQLite
// TEXT-comparison reason as UpdateDeviceHeartbeat.
func (s *DefaultDeviceStore) UpdateDeviceLastConfigUpdate(connectID string, at time.Time, configHash string) error {
	res := s.DB.Model(&types.Device{}).Where("connect_id = ?", connectID).Updates(map[string]any{
		"last_config_update_at": at.UTC(),
		"last_config_hash":      configHash,
	})
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

func (s *DefaultDeviceStore) UpdateDeviceCPUCores(connectID string, cores int) error {
	res := s.DB.Model(&types.Device{}).Where("connect_id = ?", connectID).Update("cpu_cores", cores)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

func (s *DefaultDeviceStore) UpdateDeviceMACAddress(connectID, mac string) error {
	res := s.DB.Model(&types.Device{}).Where("connect_id = ?", connectID).Update("mac_address", mac)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

// UpdateDeviceModel links deviceID to a hardware model - see
// types.Device.Model's doc comment. Keyed by int primary key rather than
// connect_id: called from mqttservice.recordHardwareModel, which already has
// the device's int ID off the dispatching Task row.
func (s *DefaultDeviceStore) UpdateDeviceModel(deviceID int, model string) error {
	res := s.DB.Model(&types.Device{}).Where("id = ?", deviceID).Update("model", model)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

// UpdateDeviceFirmwareVersion stores the OpenWrt release version deviceID
// just reported - a firmware upgrade changes it, so a differing value is
// simply taken over (unlike UpdateDeviceModel's single-shot link).
func (s *DefaultDeviceStore) UpdateDeviceFirmwareVersion(deviceID int, version string) error {
	res := s.DB.Model(&types.Device{}).Where("id = ?", deviceID).Update("firmware_version", version)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

// UpdateDeviceAgentVersion stores the controller-agent package version
// connectID just reported via its heartbeat (the `v` field) - keyed by
// connect_id, called from mqttservice.recordAgentVersion.
func (s *DefaultDeviceStore) UpdateDeviceAgentVersion(connectID, version string) error {
	res := s.DB.Model(&types.Device{}).Where("connect_id = ?", connectID).Update("agent_version", version)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

// UpdateDeviceBootstrapVersion stores the controller-agent-bootstrap package
// version connectID just reported via its heartbeat (the `bv` field) - keyed by
// connect_id, called from mqttservice.recordBootstrapVersion.
func (s *DefaultDeviceStore) UpdateDeviceBootstrapVersion(connectID, version string) error {
	res := s.DB.Model(&types.Device{}).Where("connect_id = ?", connectID).Update("bootstrap_version", version)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

// UpdateDeviceApkPinVersion records the agent compatibility line a device's
// /etc/apk/world constraint was last re-pinned to - written by mqttservice
// when an apk-pin task finishes successfully.
func (s *DefaultDeviceStore) UpdateDeviceApkPinVersion(deviceID int, compat string) error {
	res := s.DB.Model(&types.Device{}).Where("id = ?", deviceID).Update("apk_pin_version", compat)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

// ListDevicesWithStaleApkPin returns every device whose stored apk pin
// (Device.ApkPinVersion) differs from expected - i.e. devices whose
// /etc/apk/world constraint still needs to be re-pinned. Used by
// internal/apkpin's reconciliation job.
func (s *DefaultDeviceStore) ListDevicesWithStaleApkPin(expected string) ([]types.Device, error) {
	var devices []types.Device
	if err := s.DB.Where("apk_pin_version <> ?", expected).Find(&devices).Error; err != nil {
		return nil, err
	}
	return devices, nil
}

// ListAgentVersions returns every non-empty controller-agent version a
// device has reported (unordered). internal/agent's discovery job seeds its
// repo probing from the highest, rather than walking up from the
// ExpectedVersion floor.
func (s *DefaultDeviceStore) ListAgentVersions() ([]string, error) {
	versions := []string{}
	if err := s.DB.Model(&types.Device{}).
		Where("agent_version <> ''").
		Pluck("agent_version", &versions).Error; err != nil {
		return nil, err
	}
	return versions, nil
}

// UpdateDeviceIPAddresses replaces the addresses a device reported. Select
// makes GORM write the column even when the list is empty.
func (s *DefaultDeviceStore) UpdateDeviceIPAddresses(deviceID int, ips []types.DeviceIP) error {
	res := s.DB.Model(&types.Device{}).Where("id = ?", deviceID).Select("ip_addresses").Updates(&types.Device{IPAddresses: ips})
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

// UpdateDeviceComment replaces the user-written comment (ErrNotFound if no
// such device).
func (s *DefaultDeviceStore) UpdateDeviceComment(deviceID int, comment string) error {
	res := s.DB.Model(&types.Device{}).Where("id = ?", deviceID).Update("comment", comment)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

// UpdateDeviceName replaces the user-facing name (ErrNotFound if no such
// device). The name also derives the device's hostname (configtemplate), so a
// rename turns the device's config status "outdated" until its next apply.
func (s *DefaultDeviceStore) UpdateDeviceName(deviceID int, name string) error {
	res := s.DB.Model(&types.Device{}).Where("id = ?", deviceID).Update("name", name)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

// UpdateDeviceGroup moves a device into another group (ErrNotFound if no
// such device). The caller checks the group exists. Per-device overrides
// stay as they are: one whose VLAN the new group lacks is shown as
// "Deleted VLAN" on the device page, where it can be removed.
func (s *DefaultDeviceStore) UpdateDeviceGroup(deviceID, groupID int) error {
	res := s.DB.Model(&types.Device{}).Where("id = ?", deviceID).Update("group_id", groupID)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

// SetDeviceOnline marks connectID online at at - a no-op (nil error) if
// already online. See db.DeviceStore's doc comment for the full contract;
// the transaction keeps the Device row and its OnlineTransition history
// consistent (never one without the other). at is normalized to UTC before
// storing - same SQLite TEXT-comparison caveat as DefaultStatStore.AddStat:
// ListOnlineTransitions/stat.HandleGetOnlineHistory compare against
// UTC-zoned bounds, so a non-UTC offset (e.g. a bare time.Now() on a
// non-UTC host) would silently never match.
func (s *DefaultDeviceStore) SetDeviceOnline(connectID string, at time.Time) error {
	at = at.UTC()
	return s.DB.Transaction(func(tx *gorm.DB) error {
		var d types.Device
		if err := tx.Where("connect_id = ?", connectID).First(&d).Error; err != nil {
			return translateNotFound(err)
		}
		if d.Online {
			return nil
		}

		if err := tx.Model(&types.Device{}).Where("id = ?", d.ID).Updates(map[string]any{
			"online":                true,
			"last_online_change_at": at,
		}).Error; err != nil {
			return err
		}

		// Close whatever transition is currently open for this device, if
		// any - there's at most one (a device can't go online twice in a
		// row without an offline in between, since this whole method is a
		// no-op once already online).
		return tx.Model(&types.OnlineTransition{}).
			Where("device_id = ? AND came_back_online_at IS NULL", d.ID).
			Update("came_back_online_at", at).Error
	})
}

// SetDeviceOffline marks connectID offline, opening a new OnlineTransition
// row dated wentOfflineAt - a no-op (nil error) if already offline.
// wentOfflineAt is caller-supplied so internal/cleanup's heartbeat-fallback
// job can backdate it to the device's last-known-good timestamp. Normalized
// to UTC before storing - see SetDeviceOnline's doc comment for why.
func (s *DefaultDeviceStore) SetDeviceOffline(connectID string, wentOfflineAt time.Time) error {
	wentOfflineAt = wentOfflineAt.UTC()
	return s.DB.Transaction(func(tx *gorm.DB) error {
		var d types.Device
		if err := tx.Where("connect_id = ?", connectID).First(&d).Error; err != nil {
			return translateNotFound(err)
		}
		if !d.Online {
			return nil
		}

		if err := tx.Model(&types.Device{}).Where("id = ?", d.ID).Updates(map[string]any{
			"online":                false,
			"last_online_change_at": wentOfflineAt,
		}).Error; err != nil {
			return err
		}

		return tx.Create(&types.OnlineTransition{DeviceID: d.ID, WentOfflineAt: wentOfflineAt}).Error
	})
}

// ListStaleOnlineDevices returns every device still Online whose
// LastHeartbeatAt predates cutoff - or, for one that connected but never
// sent a heartbeat yet, its LastOnlineChangeAt instead.
func (s *DefaultDeviceStore) ListStaleOnlineDevices(cutoff time.Time) ([]types.Device, error) {
	devices := []types.Device{}
	if err := s.DB.Where(
		"online = ? AND (last_heartbeat_at < ? OR (last_heartbeat_at IS NULL AND (last_online_change_at IS NULL OR last_online_change_at < ?)))",
		true, cutoff.UTC(), cutoff.UTC(),
	).Order("id ASC").Find(&devices).Error; err != nil {
		return nil, err
	}
	return devices, nil
}

// translateNotFound maps GORM's sentinel to this package's own, so callers
// throughout the codebase keep doing errors.Is(err, db.ErrNotFound) without
// caring which ORM/driver is underneath.
func translateNotFound(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return err
}

func checkAffected(rowsAffected int64) error {
	if rowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}
