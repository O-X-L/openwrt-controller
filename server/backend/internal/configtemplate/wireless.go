package configtemplate

import (
	"controller/internal/config/openwrt_models"
	"controller/internal/types"
)

// wifiSettings is one flattened, template-ready WIFI entry - every field a
// plain value, defaults already applied (see flattenWifi). Go templates
// only treat a pointer's own zero value (nil) as falsy in an {{if}} -
// a non-nil *bool pointing at false is still truthy, so
// types.DeviceWirelessWIFISettings' pointer fields (see its own doc
// comment on why they aren't resolved via group-inheritance the way
// EffectiveDeviceWirelessSettings' own fields are) can never be handed to
// the template directly.
type wifiSettings struct {
	UID string

	Wifi2G          bool
	Wifi5G          bool
	Wifi6G          bool
	NetworkUntagged bool
	NetworkVLANUID  string
	Isolate         bool
	Usteer          bool

	SSID       string
	Hidden     bool
	Encryption string
	Key        string

	MACFilterType string
	MACFilterList []string
}

// flattenWifi dereferences w's pointer fields, applying each one's
// documented fallback (see types.DeviceWirelessWIFISettings) when nil.
func flattenWifi(w types.DeviceWirelessWIFISettings) wifiSettings {
	return wifiSettings{
		UID:             w.UID,
		Wifi2G:          boolOr(w.Wifi2G, true),
		Wifi5G:          boolOr(w.Wifi5G, true),
		Wifi6G:          boolOr(w.Wifi6G, true),
		NetworkUntagged: boolOr(w.NetworkUntagged, false),
		NetworkVLANUID:  stringOr(w.NetworkVLANUID, ""),
		Isolate:         boolOr(w.Isolate, true),
		Usteer:          boolOr(w.Usteer, true),
		SSID:            w.SSID,
		Hidden:          boolOr(w.Hidden, false),
		Encryption:      normalizeEncryption(stringOr(w.Encryption, DefaultEncryption)),
		Key:             w.Key,
		MACFilterType:   stringOr(w.MACFilterType, "disable"),
		MACFilterList:   w.MACFilterList,
	}
}

func boolOr(p *bool, fallback bool) bool {
	if p == nil {
		return fallback
	}
	return *p
}

func intOr(p *int, fallback int) int {
	if p == nil {
		return fallback
	}
	return *p
}

func stringOr(p *string, fallback string) string {
	if p == nil {
		return fallback
	}
	return *p
}

// wirelessSettings is templates/device/wireless/default.go.tmpl's
// ".Settings" - EffectiveDeviceWirelessSettings' own fields copied
// verbatim (already plain values, no pointers - see its doc comment), but
// WIFIs flattened via flattenWifi.
type wirelessSettings struct {
	CountryCode string
	LogLevel    int

	Wifi2GDisabled bool
	Wifi2GHTMode   string
	Wifi2GChannels []int

	Wifi5GDisabled bool
	Wifi5GHTMode   string
	Wifi5GChannels []int

	Wifi6GDisabled bool
	Wifi6GHTMode   string
	Wifi6GChannels []int

	WIFIs []wifiSettings

	// Usteer (templates/device/usteer): the settings, whether it is active
	// (see UsteerActive) and the network it talks to the other access points
	// on - only set when rendering the usteer file.
	UsteerActive                 bool
	UsteerNetwork                string
	UsteerLoadBalancingThreshold int
	UsteerBandSteeringThreshold  int
	UsteerRoamScanSNR            int
	UsteerRoamTriggerSNR         int
	UsteerSignalDiffThreshold    int
}

// WirelessData is templates/device/wireless/default.go.tmpl's expected
// data root.
type WirelessData struct {
	Model    openwrt_models.OpenWRTModel
	Settings wirelessSettings
}

// UsteerActive reports whether usteer is to run: enabled, and at least one
// Wi-Fi network takes part. With no network selected its ssid_list would be
// empty, which makes usteer steer every network - so that case is "off".
func UsteerActive(settings types.EffectiveDeviceWirelessSettings) bool {
	if !settings.UsteerEnabled {
		return false
	}
	for _, w := range settings.WIFIs {
		if boolOr(w.Usteer, true) {
			return true
		}
	}
	return false
}

func wirelessView(settings types.EffectiveDeviceWirelessSettings) wirelessSettings {
	wifis := make([]wifiSettings, len(settings.WIFIs))
	for i, w := range settings.WIFIs {
		wifis[i] = flattenWifi(w)
	}
	return wirelessSettings{
		CountryCode:                  settings.CountryCode,
		LogLevel:                     settings.LogLevel,
		Wifi2GDisabled:               settings.Wifi2GDisabled,
		Wifi2GHTMode:                 settings.Wifi2GHTMode,
		Wifi2GChannels:               settings.Wifi2GChannels,
		Wifi5GDisabled:               settings.Wifi5GDisabled,
		Wifi5GHTMode:                 settings.Wifi5GHTMode,
		Wifi5GChannels:               settings.Wifi5GChannels,
		Wifi6GDisabled:               settings.Wifi6GDisabled,
		Wifi6GHTMode:                 settings.Wifi6GHTMode,
		Wifi6GChannels:               settings.Wifi6GChannels,
		WIFIs:                        wifis,
		UsteerActive:                 UsteerActive(settings),
		UsteerLoadBalancingThreshold: settings.UsteerLoadBalancingThreshold,
		UsteerBandSteeringThreshold:  settings.UsteerBandSteeringThreshold,
		UsteerRoamScanSNR:            settings.UsteerRoamScanSNR,
		UsteerRoamTriggerSNR:         settings.UsteerRoamTriggerSNR,
		UsteerSignalDiffThreshold:    settings.UsteerSignalDiffThreshold,
	}
}

// RenderWireless renders the wireless config file for a device linked to
// model, given its group's resolved wireless settings.
func RenderWireless(model openwrt_models.OpenWRTModel, settings types.EffectiveDeviceWirelessSettings) (string, error) {
	return renderTemplate("wireless", "default", WirelessData{Model: model, Settings: wirelessView(settings)})
}

// RenderUsteer renders /etc/config/usteer: the usteer settings of the group's
// wireless settings, with the Wi-Fi networks that take part, and network - the
// interface the access points talk to each other on (see
// deviceconfig.usteerNetwork). An inactive usteer renders a stub that only
// says so, so that switching it off changes the file and is therefore applied.
func RenderUsteer(model openwrt_models.OpenWRTModel, settings types.EffectiveDeviceWirelessSettings, network string) (string, error) {
	view := wirelessView(settings)
	view.UsteerNetwork = network
	return renderTemplate("usteer", "default", WirelessData{Model: model, Settings: view})
}

// DefaultEncryption is used for an SSID that names none: WPA2/WPA3 mixed
// (OpenWrt's "sae-mixed"), which both older and newer clients can join.
const DefaultEncryption = "sae-mixed"

// normalizeEncryption maps the "psk3" an earlier version stored and
// defaulted to - not an encryption OpenWrt knows (WPA3-Personal is "sae") -
// to the default, so such an SSID renders into a config that works.
func normalizeEncryption(e string) string {
	if e == "psk3" {
		return DefaultEncryption
	}
	return e
}
