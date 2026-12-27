package task

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-playground/validator/v10"

	"controller/internal/agent"
	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/httputil"
	"controller/internal/mqttservice"
	tasks_mgmt "controller/internal/tasks/mgmt"
	"controller/internal/types"
	"controller/internal/util"
)

// HandleCreatePackageUpgrade upgrades an apk package on a device: an ordinary
// handle_generic_task whose command is built by tasks_mgmt.PackageUpgradeCommand
// ("apk update && apk upgrade <pkg>") - except when the package is the
// controller-agent itself, which uses tasks_mgmt.PackageUpgradeCommandAgentUpgrade
// (the bootstrap's detached self-restart variant, see that function's doc
// comment). Delivered under its own task kind (config.TASK_KIND_PACKAGE_UPGRADE)
// so the management-task lock can identify an in-flight package upgrade without
// inspecting payloads. Allowed for an unmanaged device too (it has no config to
// resolve), but not for one that is offline: a publish to it would be lost
// without a trace, and the upgrade is a one-shot action the user is waiting for.
func HandleCreatePackageUpgrade(store *db.DataStore, v *validator.Validate, publisher mqttservice.Publisher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		deviceID, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid device id", http.StatusBadRequest)
			return
		}

		var req types.PackageUpgradeRequest
		if err = json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		if err = v.Struct(req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		// The package name is interpolated verbatim into a shell command, so
		// restrict it to the apk package-name charset (see
		// tasks_mgmt.ValidApkPackageName) - defense-in-depth, since the
		// generic-task endpoint already trusts an admin with arbitrary commands.
		if !tasks_mgmt.ValidApkPackageName(req.Package) {
			http.Error(w, "Invalid package name", http.StatusBadRequest)
			return
		}

		d, err := store.Device.GetDeviceByID(deviceID)
		if errors.Is(err, db.ErrNotFound) {
			http.Error(w, "Device not found", http.StatusNotFound)
			return
		}
		if err != nil {
			slog.Error("failed to load device", "device_id", deviceID, "error", err)
			http.Error(w, "Failed to dispatch package upgrade", http.StatusInternalServerError)
			return
		}
		if !publisher.IsDeviceConnected(d.ConnectID) {
			http.Error(w, "Device is offline - the package upgrade would be lost", http.StatusConflict)
			return
		}

		// No other disruptive task (firmware upgrade / package upgrade / reboot)
		// may be in flight - see rejectIfDisruptiveTaskActive.
		if rejectIfDisruptiveTaskActive(w, store, deviceID) {
			return
		}

		// A redundant agent upgrade is a no-op on the device (apk upgrade finds
		// nothing to do) and would needlessly restart the agent. Skip it when the
		// device already reports the newest confirmed version. Only for the agent
		// package - there's no "expected version" for any other package, and only
		// when the discovery job has actually confirmed a latest version (Classify
		// otherwise falls back to the compatibility line).
		if req.Package == tasks_mgmt.PACKAGE_CONTROLLER_AGENT && agent.LatestVersion() != "" &&
			agent.Classify(d.AgentVersion) == agent.StatusUpToDate {
			http.Error(w, "Device is already running the latest agent version", http.StatusConflict)
			return
		}

		// The agent package is special: upgrading it terminates the process running
		// this command, so it uses the bootstrap's detached self-restart variant.
		// Chain the bootstrap upgrade first (foreground, safe) unless the device's
		// bootstrap is definitely current, so the entry point that stops/restarts
		// the agent is itself current - essential for devices whose bootstrap
		// predates the `upgrade` action (or whose agent does not report `bv` yet).
		cmd := tasks_mgmt.PackageUpgradeCommand(req.Package)
		if req.Package == tasks_mgmt.PACKAGE_CONTROLLER_AGENT {
			if agent.BootstrapUpToDate(d.BootstrapVersion) {
				cmd = tasks_mgmt.PackageUpgradeCommandAgentUpgrade()
			} else {
				cmd = tasks_mgmt.PackageUpgradeCommandAgentUpgradeChained()
			}
		}

		taskID := util.GenerateHexID(8)
		payload := types.AgentTaskPayload{
			ID:       taskID,
			Task:     cmd,
			Triggers: []string{"start", "end"},
			Persist:  false,
		}
		payloadJSON, err := json.Marshal(payload)
		if err != nil {
			http.Error(w, "Failed to build task", http.StatusInternalServerError)
			return
		}

		respondWithDispatch(w, store, publisher, deviceID, config.TASK_KIND_PACKAGE_UPGRADE, taskID, string(payloadJSON), false)
	}
}
