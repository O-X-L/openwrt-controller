package device

import (
	"encoding/json"
	"testing"

	"controller/internal/config"
	"controller/internal/db"
	tasks_mgmt "controller/internal/tasks/mgmt"
	"controller/internal/types"
)

func TestAttachActiveTasks(t *testing.T) {
	rebootPayload, _ := json.Marshal(types.AgentTaskPayload{ID: "r", Task: tasks_mgmt.TASK_COMMAND_REBOOT})
	store := &db.DataStore{Task: &db.TestMockTaskStore{
		ListActiveTasksFunc: func(ids []int) ([]types.Task, error) {
			return []types.Task{
				{DeviceID: 1, Kind: config.TASK_KIND_SYSTEM_UPGRADE, PayloadJSON: `{"id":"u"}`},
				{DeviceID: 2, Kind: config.TASK_KIND_GENERIC, PayloadJSON: string(rebootPayload)},
				// a non-reboot generic task must not lock anything
				{DeviceID: 3, Kind: config.TASK_KIND_GENERIC, PayloadJSON: `{"id":"g","task":"echo hi"}`},
				{DeviceID: 5, Kind: config.TASK_KIND_PACKAGE_UPGRADE, PayloadJSON: `{"id":"p"}`},
			}, nil
		},
	}}

	devices := []types.Device{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}, {ID: 5}}
	attachActiveTasks(store, devices)

	want := map[int]string{1: "upgrade", 2: "reboot", 3: "", 4: "", 5: "package-upgrade"}
	for i, d := range devices {
		if d.ActiveTask != want[d.ID] {
			t.Errorf("device %d (index %d): ActiveTask = %q, want %q", d.ID, i, d.ActiveTask, want[d.ID])
		}
	}
}
