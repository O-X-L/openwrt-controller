package configtemplate

import (
	"controller/internal/config/openwrt_models"
	"controller/internal/types"
)

// SystemDevice is the subset of types.Device
// templates/device/system/default.go.tmpl needs.
type SystemDevice struct {
	ID    int
	Name  string
	Kind  string
	Model openwrt_models.OpenWRTModel
}

// SystemData is templates/device/system/default.go.tmpl's expected data
// root.
type SystemData struct {
	Device   SystemDevice
	Settings types.EffectiveDeviceSystemSettings
}

// RenderSystem renders the system config file for one device, given its
// group's resolved system settings.
func RenderSystem(deviceID int, deviceName string, model openwrt_models.OpenWRTModel, settings types.EffectiveDeviceSystemSettings) (string, error) {
	kind := "router"
	if model.AP {
		kind = "ap"
	}

	return renderTemplate("system", "default", SystemData{
		Device:   SystemDevice{ID: deviceID, Name: deviceName, Kind: kind, Model: model},
		Settings: settings,
	})
}
