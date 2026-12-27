package types

import "time"

// DevicePackage is one installed apk package on a device, recorded by the
// hourly installed-packages monitoring task (monitor.TypeInstalledPackages).
// The device_packages table is replaced wholesale on each report - it is the
// device's *current* package inventory, not an append-only history.
type DevicePackage struct {
	ID       int    `json:"-" gorm:"column:id;primaryKey"`
	DeviceID int    `json:"-" gorm:"column:device_id;not null;index"`
	Name     string `json:"name" gorm:"column:name;not null"`
	Version  string `json:"version" gorm:"column:version;not null;default:''"`
	// UpdatedAt is when this row was last written (the report it belongs to).
	UpdatedAt time.Time `json:"updated_at" gorm:"column:updated_at"`
}
