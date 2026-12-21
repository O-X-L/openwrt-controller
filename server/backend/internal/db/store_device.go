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
// callers resolve which group IDs they mean first (a single direct group, or
// a whole subtree via GroupStore.ListDescendantGroupIDs) - this method
// itself stays ignorant of group-tree structure, same separation of
// concerns as groupChainToRoot living in store_group.go rather than here.
func (s *DefaultDeviceStore) ListDevicesByGroups(groupIDs []int) ([]types.Device, error) {
	devices := []types.Device{}
	if err := s.DB.Where("group_id IN ?", groupIDs).Order("id ASC").Find(&devices).Error; err != nil {
		return nil, err
	}
	return devices, nil
}

// DeleteDevice removes an device and permanently revokes its
// client-certificate in the same transaction: the revocation record
// (types.RevokedCertificate, keyed by connect_id, checked at the TLS
// handshake level by internal/mqttservice's VerifyPeerCertificate hook)
// must never be written without the device actually being deleted, or vice
// versa - a device that fails to get deleted must keep working, and a
// device that does get deleted must never keep a live cert.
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

// UpdateDeviceHeartbeat normalizes at to UTC before storing, same reasoning
// (and same requirement, for the exact same SQLite TEXT-comparison caveat)
// as DefaultStatStore.AddStat's own doc comment - required here too since
// internal/db.DefaultDeviceStore.ListStaleOnlineDevices compares this
// column against a UTC-zoned cutoff.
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
// types.Device.Model's doc comment. Keyed by the int primary key rather
// than connect_id like UpdateDeviceHeartbeat/UpdateDeviceMACAddress: unlike
// those (called directly off an incoming MQTT topic, which only carries
// connect_id), this is called from mqttservice.recordHardwareModel, which
// already has the device's int ID off the dispatching Task row.
func (s *DefaultDeviceStore) UpdateDeviceModel(deviceID int, model string) error {
	res := s.DB.Model(&types.Device{}).Where("id = ?", deviceID).Update("model", model)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

// UpdateDeviceFirmwareVersion stores the OpenWrt release version deviceID
// just reported - a non-empty value replaces the stored one (a firmware
// upgrade changes it, so a differing value is expected and simply taken
// over, unlike UpdateDeviceModel's single-shot link).
func (s *DefaultDeviceStore) UpdateDeviceFirmwareVersion(deviceID int, version string) error {
	res := s.DB.Model(&types.Device{}).Where("id = ?", deviceID).Update("firmware_version", version)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

// UpdateDeviceAgentVersion stores the controller-agent package version
// connectID just reported via its heartbeat (the `v` field). Keyed by
// connect_id like UpdateDeviceHeartbeat: called from mqttservice.
// recordAgentVersion, which only writes when the value changed.
func (s *DefaultDeviceStore) UpdateDeviceAgentVersion(connectID, version string) error {
	res := s.DB.Model(&types.Device{}).Where("connect_id = ?", connectID).Update("agent_version", version)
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

// UpdateDeviceIPAddresses replaces the addresses a device reported. Select
// makes GORM write the column even when the list is empty.
func (s *DefaultDeviceStore) UpdateDeviceIPAddresses(deviceID int, ips []types.DeviceIP) error {
	res := s.DB.Model(&types.Device{}).Where("id = ?", deviceID).Select("ip_addresses").Updates(&types.Device{IPAddresses: ips})
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

// UpdateDeviceComment replaces the user-written comment of a device
// (ErrNotFound if there is no such device).
func (s *DefaultDeviceStore) UpdateDeviceComment(deviceID int, comment string) error {
	res := s.DB.Model(&types.Device{}).Where("id = ?", deviceID).Update("comment", comment)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

// UpdateDeviceGroup moves a device into another group (ErrNotFound if
// there is no such device). The caller checks that the group exists. The
// device's per-device overrides stay as they are: one whose VLAN the new
// group doesn't have is ignored by the renderer and shown as "Deleted VLAN"
// on the device page, where it can be removed.
func (s *DefaultDeviceStore) UpdateDeviceGroup(deviceID, groupID int) error {
	res := s.DB.Model(&types.Device{}).Where("id = ?", deviceID).Update("group_id", groupID)
	if res.Error != nil {
		return res.Error
	}
	return checkAffected(res.RowsAffected)
}

// SetDeviceOnline marks connectID online at "at" - a no-op (nil error) if
// it's already online. See db.DeviceStore's doc comment for the full
// contract; the transaction here is what keeps the Device row and its
// OnlineTransition history consistent (never one without the other). at is
// normalized to UTC before being stored - same SQLite TEXT-comparison
// caveat as DefaultStatStore.AddStat's own doc comment: db.OnlineTransitionStore.
// ListOnlineTransitions and stat.HandleGetOnlineHistory both compare
// went_offline_at/came_back_online_at against UTC-zoned from/to bounds, so
// a value stored with a non-UTC offset (e.g. a caller passing a bare
// time.Now() on a non-UTC host) would silently never match - exactly the
// gap that let a real end-to-end takeover/reconnect test pass on a UTC
// host while failing on a non-UTC one.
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
// row dated wentOfflineAt - a no-op (nil error) if it's already offline.
// wentOfflineAt is caller-supplied (not time.Now() here) so
// internal/cleanup's heartbeat-fallback job can backdate it to the
// device's own last-known-good timestamp instead of the moment the sweep
// noticed - see that job's doc comment. Normalized to UTC before storing -
// see SetDeviceOnline's doc comment for why.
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

// ListStaleOnlineDevices returns every device still marked Online whose
// LastHeartbeatAt predates cutoff - or, for a device that connected but has
// never sent one yet (a real but narrow window right after connect, well
// within any sane fallback timeout), its LastOnlineChangeAt instead.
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
