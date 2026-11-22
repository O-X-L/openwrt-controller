//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"controller/internal/config"
	tasks_mgmt "controller/internal/tasks/mgmt"
	"controller/internal/types"
)

func postReboot(t *testing.T, apiURL string, deviceID int) *http.Response {
	t.Helper()
	return apiRequest(t, http.MethodPost, fmt.Sprintf("%s/api/devices/%d/reboot", apiURL, deviceID), nil)
}

// A reboot is a generic task running `reboot` (allowed on an unmanaged
// device): dispatched to a connected agent, finished by its end event, and
// listed under management with its command. A device that is not connected
// is refused with 409 instead of leaving a task that can only time out.
func TestEndToEndReboot(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, mqttAddr, tlsConfig, _, _, _, cleanup := setupStack(t, driver)
			defer cleanup()

			offlineID, _, _ := createDevice(t, apiURL, "it-reboot-offline")
			resp := postReboot(t, apiURL, offlineID)
			resp.Body.Close()
			if resp.StatusCode != http.StatusConflict {
				t.Fatalf("expected 409 for a device that never connected, got %d", resp.StatusCode)
			}

			deviceID, connectID, connectKey := createDevice(t, apiURL, "it-reboot")
			agent := connectSimulatedAgent(t, mqttAddr, tlsConfig, connectID, connectKey)
			defer agent.disconnect()
			agent.respondToGenericTasks(connectID)
			time.Sleep(300 * time.Millisecond)

			resp = postReboot(t, apiURL, deviceID)
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusCreated {
				t.Fatalf("expected 201 for a reboot, got %d", resp.StatusCode)
			}
			var task types.Task
			if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
				t.Fatalf("failed to decode the task: %v", err)
			}
			if final := pollUntilTerminal(t, apiURL, task.TaskID); final.Status != config.TASK_STATUS_FINISHED {
				t.Fatalf("expected the reboot task to finish, got %q", final.Status)
			}

		page := getTaskList(t, apiURL, deviceID, "category=management")
		if len(page.Tasks) != 1 || page.Tasks[0].Command != tasks_mgmt.TASK_LABEL_REBOOT {
			t.Fatalf("expected one management task with command 'reboot', got %+v", page.Tasks)
		}
		})
	}
}
