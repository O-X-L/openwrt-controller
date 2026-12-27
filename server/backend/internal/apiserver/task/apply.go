package task

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"controller/internal/config"
	"controller/internal/config/openwrt_models"
	"controller/internal/db"
	"controller/internal/deviceconfig"
	"controller/internal/httputil"
	"controller/internal/mqttservice"
	"controller/internal/types"
	"controller/internal/util"
)

const (
	verifyPingAttempts = 40
	verifyPingTimeout  = 2
	verifyWifiTimeout  = 120 // some AP's are pretty slow with starting it

	// verifyWifiChangeWindowMinutes is how recently /etc/config/wireless must
	// have been rewritten for the Wi-Fi count check to run. The agent only
	// rewrites the file when it deploys a config update, so a fresh mtime
	// means "post-apply" and an old one means the agent's pre-update health
	// check - this lets the same verify script skip the pre-check without the
	// agent knowing which phase it is in. Sized to cover the time between the
	// deploy and this check: the apply commands, the 5s stabilization pause
	// and the ping check that runs first (which only reaches the Wi-Fi check
	// when it succeeded quickly).
	verifyWifiChangeWindowMinutes = 3
)

// verifyCommandPingController checks that the device can still reach the
// controller; if it can't, the agent rolls the update back rather than leaving
// the device cut off and unmanaged. The target is the server the agent itself
// is configured to connect to (its UCI `server`) - exactly the path that has to
// keep working, not whatever the global settings say today. busybox ping
// resolves hostnames, so DNS is checked too. Up to verifyPingAttempts tries
// (the network is usually still coming back up after a restart), one ping
// waiting at most verifyPingTimeout s each. Like every verify command it is one
// self-contained shell script - see verifyCommands.
func verifyCommandPingController() string {
	script := strings.Join([]string{
		`h=$(uci -q get controller-agent.main.server)`,
		`[ -n "$h" ] || { echo "no controller-agent server configured"; exit 1; }`,
		`i=0`,
		`while [ $i -lt %d ]; do`,
		`  ping -c1 -W%d "$h" >/dev/null 2>&1 && echo ok && exit 0`,
		`  i=$((i+1)); sleep 1`,
		`done`,
		`echo "controller $h unreachable"`,
		`exit 1`,
	}, "\n")
	return fmt.Sprintf(script, verifyPingAttempts, verifyPingTimeout)
}

// verifyCommandWifiLoaded checks that the number of SSIDs that should have come
// up actually did. A bad wireless config (invalid channel, encryption, ...)
// makes `wifi reload` silently fail to bring one or more up, and nothing else
// would turn that into a failed verification. Only added for AP models (see
// verifyCommands): a device without radios has no Wi-Fi to check.
//
// expected is computed by the backend (HandleApplyConfig) from the device's
// linked model and resolved wireless settings - exactly the wifi-iface sections
// the just-rendered /etc/config/wireless deploys on enabled radios. SSIDs on a
// globally disabled or per-network-switched-off band are excluded, as are radios
// the model lacks - so deliberately disabling a band doesn't cause a false
// rollback.
//
// Guarded by the wireless file's mtime: the agent only rewrites
// /etc/config/wireless when deploying an update, so a fresh mtime means
// "post-apply" (run the check) and an old one means the agent's pre-update
// health check (skip it - the running config is the old one, and counting it
// against the new expected count would warn spuriously). See
// verifyWifiChangeWindowMinutes. Polls up to verifyWifiTimeout seconds: radios
// come up asynchronously after `wifi reload`.
//
// POSIX `sh` (busybox ash) - the agent runs each verify command in its own shell
// - so it sticks to `[ ]`, `$( )` and pipelines, never `[[ ]]`.
func verifyCommandWifiLoaded(expected int) string {
	script := strings.Join([]string{
		`if find /etc/config/wireless -mmin -%d 2>/dev/null | grep -q .; then`,
		`  i=0`,
		`  while [ "$i" -lt %d ]; do`,
		`    actual=$(iwinfo 2>/dev/null | grep -c 'ESSID:')`,
		`    [ "$actual" -eq %d ] && echo ok && exit 0`,
		`    i=$((i+1)); [ "$i" -lt %d ] && sleep 1`,
		`  done`,
		`  echo "not all configured wifi SSIDs were loaded: expected %d, got $actual"`,
		`  exit 1`,
		`fi`,
		`exit 0`,
	}, "\n")
	return fmt.Sprintf(script, verifyWifiChangeWindowMinutes, verifyWifiTimeout, expected, verifyWifiTimeout, expected)
}

// verifyCommands is the list of checks the agent runs to decide whether a
// config update worked. ap selects whether to include the Wi-Fi check - only
// devices whose linked model has radios (Model.AP) have Wi-Fi to verify;
// expectedWifi is the number of SSIDs the backend expects to come up. To add a
// check, add a function like verifyCommandPingController and list it here.
//
// How the agent uses the list: it runs the commands in order and stops at the
// first non-zero exit (a failed verification; the agent rolls the update back).
// It runs the list after applying (following a short network-settle pause) and
// once before applying, to learn whether the device was healthy to begin with
// (a failure there is only a warning, not a stop); the Wi-Fi check self-skips in
// that pre-apply pass via its mtime guard. Whatever the commands print becomes
// the task's "Verify output" in the WebUI.
//
// Every command must be self-contained: the agent runs each in its own shell,
// so a variable set by one is gone in the next. Splitting a check over several
// commands makes every update fail verification - keep each check one script.
func verifyCommands(ap bool, expectedWifi int) []string {
	commands := []string{verifyCommandPingController()}
	if ap {
		commands = append(commands, verifyCommandWifiLoaded(expectedWifi))
	}
	return commands
}

// HandleApplyConfig resolves the device's group settings (network, system,
// wireless, usteer), renders the four config files for its hardware model and
// dispatches them as one handle_config_update task (Roadmap.md's E14, manual
// variant). Offline devices are rejected: a publish to one is dropped
// silently (E17).
func HandleApplyConfig(store *db.DataStore, publisher mqttservice.Publisher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		deviceID, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid device id", http.StatusBadRequest)
			return
		}

		d, err := store.Device.GetDeviceByID(deviceID)
		if errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Device not found", http.StatusNotFound)
			return
		}
		if err != nil {
			slog.Error("failed to load device", "device_id", deviceID, "error", err)
			http.Error(w, "Failed to apply config", http.StatusInternalServerError)
			return
		}
		if d.Model == nil {
			http.Error(w, "Device has no hardware model linked - config updates are unavailable until it reports a supported model", http.StatusBadRequest)
			return
		}
		model, ok := openwrt_models.Lookup(*d.Model)
		if !ok {
			http.Error(w, "Device's hardware model is not supported", http.StatusBadRequest)
			return
		}
		if d.MACAddress == "" {
			http.Error(w, "Device has not reported its MAC address yet - config updates are disabled until it does", http.StatusBadRequest)
			return
		}
		if !publisher.IsDeviceConnected(d.ConnectID) {
			http.Error(w, "Device is offline - config would be lost", http.StatusConflict)
			return
		}

		renderer := deviceconfig.NewRenderer(store)
		files, err := renderer.Files(d, model)
		if err != nil {
			slog.Error("failed to render device config", "device_id", deviceID, "error", err)
			http.Error(w, "Failed to render config: "+err.Error(), http.StatusUnprocessableEntity)
			return
		}

		// The number of Wi-Fi networks the just-rendered wireless config deploys,
		// for post-apply verification (see verifyCommandWifiLoaded): one per
		// (SSID, enabled band) on a non-disabled radio. Computed from the same
		// resolved settings the files were rendered from - not parsed out of the
		// device's uci - so the device-side script is a simple count-and-compare.
		expectedWifi := 0
		if model.AP {
			for _, ssid := range renderer.SSIDs(d) {
				expectedWifi += len(ssid.Bands)
			}
		}

		taskID := util.GenerateHexID(8)
		payloadJSON, err := json.Marshal(types.AgentConfigPayload{
			ID:     taskID,
			Files:  files,
			Apply:  deviceconfig.ApplyCommands(),
			Verify: verifyCommands(model.AP, expectedWifi),
		})
		if err != nil {
			http.Error(w, "Failed to build task", http.StatusInternalServerError)
			return
		}
		respondWithDispatch(w, store, publisher, deviceID, config.TASK_KIND_CONFIG, taskID, string(payloadJSON), true)
	}
}
