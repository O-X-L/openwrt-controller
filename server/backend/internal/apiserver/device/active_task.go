package device

import (
	"encoding/json"
	"log/slog"

	"controller/internal/config"
	"controller/internal/db"
	tasks_mgmt "controller/internal/tasks/mgmt"
	"controller/internal/types"
)

// attachActiveTasks fills ActiveTask of the given devices with the kind of an
// in-flight reboot/upgrade task ("upgrade" / "reboot"), leaving it empty when
// the device has none - one batch query for all of them. The WebUI greys out a
// device's action buttons while it is set. An upgrade takes priority over a
// reboot if both were somehow running at once.
func attachActiveTasks(store *db.DataStore, devices []types.Device) {
	if store.Task == nil || len(devices) == 0 {
		return
	}
	ids := make([]int, len(devices))
	for i, d := range devices {
		ids[i] = d.ID
	}
	tasks, err := store.Task.ListActiveTasks(ids)
	if err != nil {
		slog.Error("failed to list active tasks for the device response", "error", err)
		return
	}

	byDevice := map[int]string{}
	for _, t := range tasks {
		if t.Kind == config.TASK_KIND_SYSTEM_UPGRADE {
			byDevice[t.DeviceID] = "upgrade"
		}
	}
	for _, t := range tasks {
		if _, ok := byDevice[t.DeviceID]; ok {
			continue
		}
		if t.Kind != config.TASK_KIND_GENERIC {
			continue
		}
		var p types.AgentTaskPayload
		if json.Unmarshal([]byte(t.PayloadJSON), &p) == nil && p.Task == tasks_mgmt.TASK_COMMAND_REBOOT {
			byDevice[t.DeviceID] = "reboot"
		}
	}

	for i := range devices {
		if kind, ok := byDevice[devices[i].ID]; ok {
			devices[i].ActiveTask = kind
		}
	}
}
