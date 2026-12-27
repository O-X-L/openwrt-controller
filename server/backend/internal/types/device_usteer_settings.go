package types

import (
	"strconv"
	"strings"
)

// OpenWRT docs: https://openwrt.org/docs/guide-user/network/wifi/usteer

// Usteer steers clients between one network's access points: it balances load,
// moves 5 GHz-capable clients off 2.4 GHz and roams clients that hear another AP
// much better. A sub-option of the wireless settings, embedded in
// DeviceWirelessSettings / EffectiveDeviceWirelessSettings; each network opts in
// via DeviceWirelessWIFISettings.Usteer. templates/device/usteer/default.go.tmpl
// renders them.
//
// Needs the `usteer` package installed, but only where used: active = enabled
// AND at least one network takes part (an empty ssid_list would select every
// network, never what a deselected list means). Applying active Usteer to a
// device without the package fails, with a message saying so.

// USTEER_INSTALL_WAIT_SEC is how long the apply command waits before installing
// a missing package, so the just-restarted network can come back up (see
// APPLY_COMMANDS_USTEER).
const USTEER_INSTALL_WAIT_SEC = 30

// APPLY_COMMANDS_USTEER makes usteer follow /etc/config/usteer as-is - one
// command, whatever the settings, because on rollback the agent re-runs the apply
// list against the restored file, not the failed update:
//   - `config usteer` section present (the template writes one only when active):
//     install the package with apk if missing (fresh `apk update` first), then
//     enable and restart the service. Fails (and rolls back) if it can't install.
//     Waits USTEER_INSTALL_WAIT_SEC first: a first update's `network restart` just
//     before leaves the device without network for a moment.
//     todo: once package management exists (Roadmap B15/B17), drop the install/wait
//     and refuse the update when usteer isn't pre-installed.
//   - otherwise: nothing. The service isn't ours to stop (may be in use otherwise);
//     only its config file is replaced by a stub so old settings aren't left behind.
//
// deviceconfig.ApplyCommands wraps this in the "file changed" mtime guard, so it
// runs only when /etc/config/usteer actually changed.
var APPLY_COMMANDS_USTEER = []string{strings.Join([]string{
	`grep -q '^config usteer' /etc/config/usteer 2>/dev/null || exit 0`,
	`[ -x /etc/init.d/usteer ] || { sleep ` + strconv.Itoa(USTEER_INSTALL_WAIT_SEC) + `; apk update >/dev/null && apk add usteer || { echo 'the package "usteer" could not be installed - can the device reach the package feeds?'; exit 1; } }`,
	`/etc/init.d/usteer enable && /etc/init.d/usteer restart && echo ok`,
}, "\n")}

// UsteerSettings are a group's own overrides (nil = inherit), embedded in
// DeviceWirelessSettings.
type UsteerSettings struct {
	UsteerEnabled *bool `json:"usteer_enabled" gorm:"column:usteer_enabled"` // fallback: false

	// 0 switches the respective steering off (see the OpenWrt docs).
	UsteerLoadBalancingThreshold *int `json:"usteer_load_balancing_threshold" gorm:"column:usteer_load_balancing_threshold"` // clients of difference between APs; fallback: 10
	UsteerBandSteeringThreshold  *int `json:"usteer_band_steering_threshold" gorm:"column:usteer_band_steering_threshold"`   // clients of difference between 5 and 2.4 GHz; fallback: 15
	UsteerRoamScanSNR            *int `json:"usteer_roam_scan_snr" gorm:"column:usteer_roam_scan_snr"`                       // below this signal the client is asked to scan; fallback: -65
	UsteerRoamTriggerSNR         *int `json:"usteer_roam_trigger_snr" gorm:"column:usteer_roam_trigger_snr"`                 // below this signal the client is roamed away; fallback: -75
	UsteerSignalDiffThreshold    *int `json:"usteer_signal_diff_threshold" gorm:"column:usteer_signal_diff_threshold"`       // how much better another AP has to be heard; fallback: 8
}

// EffectiveUsteerSettings are the resolved values, embedded in
// EffectiveDeviceWirelessSettings.
type EffectiveUsteerSettings struct {
	UsteerEnabled                bool `json:"usteer_enabled" fallback:"false"`
	UsteerLoadBalancingThreshold int  `json:"usteer_load_balancing_threshold" fallback:"10"`
	UsteerBandSteeringThreshold  int  `json:"usteer_band_steering_threshold" fallback:"15"`
	UsteerRoamScanSNR            int  `json:"usteer_roam_scan_snr" fallback:"-65"`
	UsteerRoamTriggerSNR         int  `json:"usteer_roam_trigger_snr" fallback:"-75"`
	UsteerSignalDiffThreshold    int  `json:"usteer_signal_diff_threshold" fallback:"8"`
}
