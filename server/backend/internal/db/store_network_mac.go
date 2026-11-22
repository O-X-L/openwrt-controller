package db

import (
	"gorm.io/gorm"

	"controller/internal/types"
)

type DefaultDeviceNetworkMACStore struct {
	DB *gorm.DB
}

func (s *DefaultDeviceNetworkMACStore) ListNetworkMACs(deviceID int) ([]types.DeviceNetworkMAC, error) {
	macs := []types.DeviceNetworkMAC{}
	if err := s.DB.Where("device_id = ?", deviceID).Order("vlan_uid").Find(&macs).Error; err != nil {
		return nil, err
	}
	return macs, nil
}

// ReplaceNetworkMACs is a full-replace of the device's per-network MAC
// overrides (an empty list clears them).
func (s *DefaultDeviceNetworkMACStore) ReplaceNetworkMACs(deviceID int, macs []types.DeviceNetworkMAC) ([]types.DeviceNetworkMAC, error) {
	err := s.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("device_id = ?", deviceID).Delete(&types.DeviceNetworkMAC{}).Error; err != nil {
			return err
		}
		for i := range macs {
			macs[i].ID = 0
			macs[i].DeviceID = deviceID
		}
		if len(macs) > 0 {
			return tx.Create(&macs).Error
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return macs, nil
}
