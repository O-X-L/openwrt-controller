package task

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-playground/validator/v10"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/httputil"
	"controller/internal/mqttservice"
	tasks_mgmt "controller/internal/tasks/mgmt"
	"controller/internal/types"
	"controller/internal/util"
)

// HandleCreateGeneric dispatches a handle_generic_task message, see
// Design.md's "Tasks" section.
func HandleCreateGeneric(store *db.DataStore, v *validator.Validate, publisher mqttservice.Publisher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		deviceID, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid device id", http.StatusBadRequest)
			return
		}

		var req types.GenericTaskRequest
		if err = json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		if err = v.Struct(req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		taskID := util.GenerateHexID(8)
		payload := types.AgentTaskPayload{ID: taskID, Task: req.Task, Triggers: req.Triggers, Persist: req.Persist}
		payloadJSON, err := json.Marshal(payload)
		if err != nil {
			http.Error(w, "Failed to build task", http.StatusInternalServerError)
			return
		}

		respondWithDispatch(w, store, publisher, deviceID, config.TASK_KIND_GENERIC, taskID, string(payloadJSON), false)
	}
}

// HandleCreateConfig dispatches a handle_config_update message, see
// Design.md's "Config-Update" section.
func HandleCreateConfig(store *db.DataStore, v *validator.Validate, publisher mqttservice.Publisher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		deviceID, err := httputil.IntPathValue(r, "id")
		if err != nil {
			http.Error(w, "Invalid device id", http.StatusBadRequest)
			return
		}

		var req types.ConfigUpdateRequest
		if err = json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}
		if err = v.Struct(req); err != nil {
			http.Error(w, "Invalid request", http.StatusBadRequest)
			return
		}

		taskID := util.GenerateHexID(8)
		payload := types.AgentConfigPayload{ID: taskID, Files: req.Files, Apply: req.Apply, Verify: req.Verify}
		payloadJSON, err := json.Marshal(payload)
		if err != nil {
			http.Error(w, "Failed to build task", http.StatusInternalServerError)
			return
		}

		respondWithDispatch(w, store, publisher, deviceID, config.TASK_KIND_CONFIG, taskID, string(payloadJSON), true)
	}
}

// HandleCreateReboot reboots a device: an ordinary handle_generic_task whose
// command is tasks_mgmt.TASK_COMMAND_REBOOT (`reboot && sleep 30`) - the sleep
// keeps the shell alive until the reboot kills it, since `reboot` returns before
// the device goes down; without it the agent's "end" event would fire early and
// mark the task finished. Persisted on the device, so the agent can report the
// task as done after the system comes back (docs_dev/client/agent.md's "Recovery
// after a reboot or restart"). Allowed for an unmanaged device too (it has no
// config to resolve), but not for an offline one: a publish to it would be lost
// without a trace (Roadmap.md's E17).
func HandleCreateReboot(store *db.DataStore, publisher mqttservice.Publisher) http.HandlerFunc {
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
			http.Error(w, "Failed to reboot device", http.StatusInternalServerError)
			return
		}
		if !publisher.IsDeviceConnected(d.ConnectID) {
			http.Error(w, "Device is offline - the reboot would be lost", http.StatusConflict)
			return
		}

		taskID := util.GenerateHexID(8)
		payload := types.AgentTaskPayload{ID: taskID, Task: tasks_mgmt.TASK_COMMAND_REBOOT, Triggers: []string{"start", "end"}, Persist: true}
		payloadJSON, err := json.Marshal(payload)
		if err != nil {
			http.Error(w, "Failed to build task", http.StatusInternalServerError)
			return
		}

		respondWithDispatch(w, store, publisher, deviceID, config.TASK_KIND_GENERIC, taskID, string(payloadJSON), false)
	}
}

// rejectIfFirmwareUpgradeActive refuses the request with 409 Conflict when the
// device already has a firmware-upgrade in flight (queued through "upgrading").
// A flash is disruptive - the device reboots into sysupgrade part-way through -
// so no other management task may be pushed onto it at the same time: the new
// task would be lost, or would interrupt the upgrade. Returns true when the
// request was rejected.
func rejectIfFirmwareUpgradeActive(w http.ResponseWriter, store *db.DataStore, deviceID int) bool {
	active, err := store.Task.HasActiveTaskOfKind(deviceID, config.TASK_KIND_SYSTEM_UPGRADE)
	if err != nil {
		slog.Error("failed to check for an active firmware upgrade", "device_id", deviceID, "error", err)
		http.Error(w, "Failed to dispatch task", http.StatusInternalServerError)
		return true
	}
	if active {
		http.Error(w, "A firmware upgrade is already in progress for this device", http.StatusConflict)
		return true
	}
	return false
}

// rejectIfPackageUpgradeActive refuses the request with 409 Conflict when the
// device already has a package-upgrade in flight. An apk upgrade may restart
// the agent and is disruptive the same way a flash is, so it is mutually
// exclusive with every other disruptive task (firmware upgrade, reboot).
// Returns true when the request was rejected.
func rejectIfPackageUpgradeActive(w http.ResponseWriter, store *db.DataStore, deviceID int) bool {
	active, err := store.Task.HasActiveTaskOfKind(deviceID, config.TASK_KIND_PACKAGE_UPGRADE)
	if err != nil {
		slog.Error("failed to check for an active package upgrade", "device_id", deviceID, "error", err)
		http.Error(w, "Failed to dispatch task", http.StatusInternalServerError)
		return true
	}
	if active {
		http.Error(w, "A package upgrade is already in progress for this device", http.StatusConflict)
		return true
	}
	return false
}

// rejectIfRebootActive refuses the request with 409 Conflict when the device
// has a reboot in flight. Reboots are dispatched as ordinary generic tasks
// (running tasks_mgmt.TASK_COMMAND_REBOOT), so unlike an upgrade they can't be
// detected by kind alone - the active tasks' payloads are inspected. Returns
// true when the request was rejected.
func rejectIfRebootActive(w http.ResponseWriter, store *db.DataStore, deviceID int) bool {
	tasks, err := store.Task.ListActiveTasks([]int{deviceID})
	if err != nil {
		slog.Error("failed to list active tasks", "device_id", deviceID, "error", err)
		http.Error(w, "Failed to dispatch task", http.StatusInternalServerError)
		return true
	}
	for _, t := range tasks {
		if t.Kind != config.TASK_KIND_GENERIC {
			continue
		}
		var p types.AgentTaskPayload
		if json.Unmarshal([]byte(t.PayloadJSON), &p) == nil && p.Task == tasks_mgmt.TASK_COMMAND_REBOOT {
			http.Error(w, "A reboot is already in progress for this device", http.StatusConflict)
			return true
		}
	}
	return false
}

// rejectIfDisruptiveTaskActive is the shared management-task lock: it refuses
// the request with 409 Conflict when the device already has a disruptive task
// in flight - a firmware upgrade, a package upgrade, or a reboot. These three
// are mutually exclusive (a second one would be lost or would interrupt the
// first). Returns true when the request was rejected.
func rejectIfDisruptiveTaskActive(w http.ResponseWriter, store *db.DataStore, deviceID int) bool {
	if rejectIfFirmwareUpgradeActive(w, store, deviceID) {
		return true
	}
	if rejectIfPackageUpgradeActive(w, store, deviceID) {
		return true
	}
	if rejectIfRebootActive(w, store, deviceID) {
		return true
	}
	return false
}

// respondWithDispatch is shared by both handlers above: it stores the task
// under the pre-generated taskID (so the response body's task_id always matches
// the ID embedded in the outbound MQTT payload) and reports the dispatch
// outcome. requireManaged gates config-update dispatch on the device having a
// hardware model linked (types.Device.Model's doc comment) - HandleCreateGeneric
// passes false since monitoring/ad-hoc generic tasks are unaffected by
// "unmanaged," only config-changes are.
func respondWithDispatch(w http.ResponseWriter, store *db.DataStore, publisher mqttservice.Publisher, deviceID int, kind, taskID, payloadJSON string, requireManaged bool) {
	e, err := store.Device.GetDeviceByID(deviceID)
	if errors.Is(err, db.ErrNotFound) {
		http.Error(w, "Device not found", http.StatusNotFound)
		return
	}
	if err != nil {
		slog.Error("failed to load device", "device_id", deviceID, "error", err)
		http.Error(w, "Failed to dispatch task", http.StatusInternalServerError)
		return
	}
	if requireManaged && e.Model == nil {
		http.Error(w, "Device has no hardware model linked - config updates are unavailable until it reports a supported model", http.StatusBadRequest)
		return
	}
	if rejectIfDisruptiveTaskActive(w, store, deviceID) {
		return
	}

	t, err := store.Task.AddTask(taskID, deviceID, kind, payloadJSON, "")
	if err != nil {
		slog.Error("failed to store task", "task_id", taskID, "error", err)
		http.Error(w, "Failed to dispatch task", http.StatusInternalServerError)
		return
	}

	if err = publisher.Publish(e.ConnectID, kind, payloadJSON); err != nil {
		slog.Error("failed to publish task", "task_id", taskID, "device_id", deviceID, "error", err)
		// A real Publish error is positive proof the task was never delivered -
		// mark it failed immediately rather than leaving it "queued" forever
		// (distinct from the case a nil Publish error still means zero clients
		// received it, Roadmap.md's E17).
		if setErr := store.Task.SetTaskStatus(taskID, config.TASK_STATUS_FAILED); setErr != nil {
			slog.Error("failed to mark task failed after publish error", "task_id", taskID, "error", setErr)
		} else {
			t.Status = config.TASK_STATUS_FAILED
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		json.NewEncoder(w).Encode(t)
		return
	}

	if err = store.Task.SetTaskStatus(taskID, config.TASK_STATUS_DISPATCHED); err != nil {
		slog.Error("failed to mark task dispatched", "task_id", taskID, "error", err)
	} else {
		t.Status = config.TASK_STATUS_DISPATCHED
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(t)
}
