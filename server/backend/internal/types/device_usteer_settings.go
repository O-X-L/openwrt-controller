package types

import (
	"strconv"
	"strings"
)

// OpenWRT docs: https://openwrt.org/docs/guide-user/network/wifi/usteer

// Usteer is a service that steers clients between the access points of one
// network: it balances their load, moves 5 GHz-capable clients off 2.4 GHz and
// roams clients that hear another access point much better. It is a
// sub-option of the wireless settings - the fields below are part of
// DeviceWirelessSettings (embedded, so one wireless row and one API object) and
// of EffectiveDeviceWirelessSettings, and every Wi-Fi network has a flag
// (DeviceWirelessWIFISettings.Usteer) saying whether it takes part.
// templates/device/usteer/default.go.tmpl renders them.
//
// Needs the `usteer` package on the device, installed beforehand - but only
// where it is used: Usteer counts as active when it is enabled AND at least one
// Wi-Fi network takes part (with an empty ssid_list usteer would handle every
// network, which is never what a deselected list means). Applying an active
// Usteer to a device without the package fails, with a message saying so.

// USTEER_INSTALL_WAIT_SEC is how long the usteer apply command waits before it
// installs a missing package, so the network restarted just before it can come
// back up (see APPLY_COMMANDS_USTEER).
const USTEER_INSTALL_WAIT_SEC = 30

// APPLY_COMMANDS_USTEER makes usteer follow /etc/config/usteer as it is on the
// device - one command, whatever the settings, because the agent runs the apply
// list again after restoring the old files when an update is rolled back, and
// then it has to follow the restored file, not the failed update:
//   - the file has a `config usteer` section (the template writes one only when
//     usteer is active): install the package with apk if it is missing (a fresh
//     `apk update` first, so the package can be found), then enable and restart
//     the service. Fails - and so rolls the update back - when it cannot be
//     installed. Before installing it waits USTEER_INSTALL_WAIT_SEC: on a first
//     update the `network restart` just before this step leaves the device
//     without a working network for a moment.
//     todo: once package management exists (Roadmap B15/B17), drop the install
//     (and the wait) here and refuse the update when usteer is not pre-installed.
//   - otherwise: nothing. The service is not touched - it is not ours to stop (it
//     may be in use for other reasons); only its config file is replaced by a stub,
//     so the old settings are not left behind for the next restart.
//
// deviceconfig.ApplyCommands wraps this in the "this file changed" mtime guard,
// so it only runs when /etc/config/usteer actually changed.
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
