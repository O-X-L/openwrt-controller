package db

import (
	"time"

	"gorm.io/gorm"

	"controller/internal/types"
)

type DefaultDevicePackageStore struct {
	DB *gorm.DB
}

// ReplaceDevicePackages atomically swaps deviceID's recorded package inventory
// for pkgs (a device's *current* installed packages, not a history). The device
// id and timestamp are stamped here, so callers pass only name+version.
func (s *DefaultDevicePackageStore) ReplaceDevicePackages(deviceID int, pkgs []types.DevicePackage) error {
	return s.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("device_id = ?", deviceID).Delete(&types.DevicePackage{}).Error; err != nil {
			return err
		}
		if len(pkgs) == 0 {
			return nil
		}
		now := time.Now().UTC()
		for i := range pkgs {
			pkgs[i].ID = 0
			pkgs[i].DeviceID = deviceID
			pkgs[i].UpdatedAt = now
		}
		return tx.Create(&pkgs).Error
	})
}

// ListDevicePackages returns deviceID's recorded packages, ordered by name.
func (s *DefaultDevicePackageStore) ListDevicePackages(deviceID int) ([]types.DevicePackage, error) {
	pkgs := []types.DevicePackage{}
	if err := s.DB.Where("device_id = ?", deviceID).Order("name").Find(&pkgs).Error; err != nil {
		return nil, err
	}
	return pkgs, nil
}
