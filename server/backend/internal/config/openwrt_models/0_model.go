// Package openwrt_models holds the fixed set of supported OpenWRT hardware
// models this server knows how to generate config for, keyed by the exact
// model string a device reports via the "hardware-model" monitoring task
// (`ubus call system board`'s "model" field - see
// mqttservice.recordHardwareModel). Split into one file per manufacturer
// (mikrotik.go, tplink.go, zyxel.go, ...) purely for readability as the
// list grows, plus one test-only pseudo-manufacturer (1_dummy.go - see its
// own doc comment) - Lookup below is the single aggregated entry point
// every caller actually uses; add a new manufacturer's map to
// Manufacturers in this file when adding its file.
package openwrt_models

type OpenWRTModel struct {
	AP               bool
	NICs             []string `default:"eth0"`
	ModeSwitch       bool     `default:"false"`
	SwitchPorts      []int
	ModeDSA          bool   `default:"false"`
	MACAddressFile   string `default:"/sys/class/net/eth0/address"`
	Wifi2GDevicePath string
	Wifi5GDevicePath string
	Wifi6GDevicePath string
	// MemoryMB is the model's built-in total RAM in MiB (the size printed on
	// the spec sheet / firmware-selector). It is informational and used by
	// the server to reason about low-end devices (e.g. deciding whether a
	// firmware upgrade is realistic); the agent keeps its own runtime memory
	// thresholds and never reads this.
	MemoryMB int
	// firmware-details for the model - can be found in the model-specific direct-link at https://firmware-selector.openwrt.org/
	FirmwarePlatform string
	FirmwareID       string
	// CompatVersion is OpenWrt's compat_version: an image declares one, and
	// `sysupgrade` refuses to flash it when it differs from the device's
	// current /etc/config/system value (unless forced), guarding a "major
	// image change" where keeping the config would break the device. Set only
	// on models whose images need it, and rendered into the system config
	// template so a firmware upgrade to a matching image is accepted.
	// see also: https://openwrt.org/docs/guide-quick-start/admingui_sysupgrade_keepsettings#upgrade_compatibility
	CompatVersion string
}

// Manufacturers indexes every supported model by manufacturer - each
// manufacturer's own map is defined in its own file. Add a new
// manufacturer's map here when adding its file; add a new model to an
// existing manufacturer's own map directly. "Dummy" (1_dummy.go) isn't a
// real manufacturer - see that file's doc comment for why it exists.
var Manufacturers = map[string]map[string]OpenWRTModel{
	"Dummy":    DUMMY,
	"Cudy":     CUDY,
	"MikroTik": MIKROTIK,
	"TP-Link":  TPLINK,
	"Ubiquiti": UBIQUITI,
	"Zyxel":    ZYXEL,
}

// byModel is the flat, all-manufacturers lookup Lookup/IsSupported use,
// built once from Manufacturers.
var byModel = buildModelIndex()

// buildModelIndex flattens Manufacturers into one map, panicking on a
// duplicate model key across manufacturers - a real bug (a model string is
// a unique hardware identifier `ubus call system board` reports, never
// intentionally shared across manufacturers), not a runtime/user condition,
// so failing loudly at package-init time beats silently letting one
// manufacturer's entry shadow another's.
func buildModelIndex() map[string]OpenWRTModel {
	index := make(map[string]OpenWRTModel)
	for manufacturer, models := range Manufacturers {
		for model, cfg := range models {
			if _, exists := index[model]; exists {
				panic("openwrt_models: duplicate model key " + model + " (manufacturer " + manufacturer + ")")
			}
			index[model] = cfg
		}
	}
	return index
}

// Lookup returns the OpenWRTModel config for a model string exactly as
// reported by `ubus call system board`'s "model" field, and whether it is
// supported at all - an unsupported model means the reporting device stays
// unmanaged, see types.Device.Model's doc comment.
func Lookup(model string) (OpenWRTModel, bool) {
	cfg, ok := byModel[model]
	return cfg, ok
}

// IsSupported reports whether model is a supported hardware model, without
// needing its full OpenWRTModel config.
func IsSupported(model string) bool {
	_, ok := byModel[model]
	return ok
}
