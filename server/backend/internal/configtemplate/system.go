package configtemplate

import "controller/internal/types"

// SystemDevice is the subset of types.Device
// templates/device/system/default.go.tmpl needs.
type SystemDevice struct {
	ID   int
	Name string
	Kind string
}

// SystemData is templates/device/system/default.go.tmpl's expected data
// root.
type SystemData struct {
	Device   SystemDevice
	Settings types.EffectiveDeviceSystemSettings
}

// RenderSystem renders the system config file for one device, given its
// group's resolved system settings.
func RenderSystem(deviceID int, deviceName string, deviceKind string, settings types.EffectiveDeviceSystemSettings) (string, error) {
	return renderTemplate("system", "default", SystemData{
		Device:   SystemDevice{ID: deviceID, Name: deviceName, Kind: deviceKind},
		Settings: settings,
	})
}
