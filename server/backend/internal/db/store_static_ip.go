package db

import (
	"gorm.io/gorm"

	"controller/internal/types"
)

type DefaultDeviceStaticIPStore struct {
	DB *gorm.DB
}

func (s *DefaultDeviceStaticIPStore) ListStaticIPs(deviceID int) ([]types.DeviceStaticIP, error) {
	ips := []types.DeviceStaticIP{}
	if err := s.DB.Where("device_id = ?", deviceID).Order("vlan_uid").Find(&ips).Error; err != nil {
		return nil, err
	}
	return ips, nil
}

// ListAllStaticIPs returns every device's static IPs in one query (for the
// device list), ordered by device and VLAN.
func (s *DefaultDeviceStaticIPStore) ListAllStaticIPs() ([]types.DeviceStaticIP, error) {
	ips := []types.DeviceStaticIP{}
	if err := s.DB.Order("device_id, vlan_uid").Find(&ips).Error; err != nil {
		return nil, err
	}
	return ips, nil
}

// ReplaceStaticIPs is a full-replace of the device's static IPs (an empty
// list clears them).
func (s *DefaultDeviceStaticIPStore) ReplaceStaticIPs(deviceID int, ips []types.DeviceStaticIP) ([]types.DeviceStaticIP, error) {
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("device_id = ?", deviceID).Delete(&types.DeviceStaticIP{}).Error; err != nil {
			return err
		}
		for i := range ips {
			ips[i].ID = 0
			ips[i].DeviceID = deviceID
		}
		if len(ips) > 0 {
			return tx.Create(&ips).Error
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return ips, nil
}
