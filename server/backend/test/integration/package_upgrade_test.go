//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"

	"controller/internal/config"
	"controller/internal/monitor"
	"controller/internal/scheduler"
	tasks_mgmt "controller/internal/tasks/mgmt"
	"controller/internal/types"
)

func postPackageUpgrade(t *testing.T, apiURL string, deviceID int, body string) *http.Response {
	t.Helper()
	return apiRequest(t, http.MethodPost, fmt.Sprintf("%s/api/devices/%d/package_upgrade", apiURL, deviceID), []byte(body))
}

// A package upgrade is a generic task running the generated apk-upgrade command
// (delivered over rx/task, so the simulated agent's generic-task echo handles
// it), dispatched under its own task kind and listed under management with a
// "package-upgrade: <pkg>" command. A device that is not connected is refused
// with 409 instead of leaving a task that can only time out.
func TestEndToEndPackageUpgrade(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, mqttAddr, tlsConfig, _, _, _, cleanup := setupStack(t, driver)
			defer cleanup()

			offlineID, _, _ := createDevice(t, apiURL, "it-pkgup-offline")
			resp := postPackageUpgrade(t, apiURL, offlineID, `{"package":"controller-agent"}`)
			resp.Body.Close()
			if resp.StatusCode != http.StatusConflict {
				t.Fatalf("expected 409 for a device that never connected, got %d", resp.StatusCode)
			}

			deviceID, connectID, connectKey := createDevice(t, apiURL, "it-pkgup")
			agent := connectSimulatedAgent(t, mqttAddr, tlsConfig, connectID, connectKey)
			defer agent.disconnect()
			agent.respondToGenericTasks(connectID)
			time.Sleep(300 * time.Millisecond)

			resp = postPackageUpgrade(t, apiURL, deviceID, `{"package":"controller-agent"}`)
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusCreated {
				t.Fatalf("expected 201 for a package upgrade, got %d", resp.StatusCode)
			}
			var task types.Task
			if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
				t.Fatalf("failed to decode the task: %v", err)
			}
			if final := pollUntilTerminal(t, apiURL, task.TaskID); final.Status != config.TASK_STATUS_FINISHED {
				t.Fatalf("expected the package-upgrade task to finish, got %q", final.Status)
			}

			page := getTaskList(t, apiURL, deviceID, "category=management")
			if len(page.Tasks) != 1 || page.Tasks[0].Command != tasks_mgmt.TASK_LABEL_PACKAGE_UPGRADE+": controller-agent" {
				t.Fatalf("expected one management task with command 'package-upgrade: controller-agent', got %+v", page.Tasks)
			}
		})
	}
}

// The hourly installed-packages monitoring task records the device's package
// inventory into the device_packages table, which GET /api/devices/{id}/packages
// serves back for the WebUI's per-package upgrade list.
func TestEndToEndInstalledPackagesInventory(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, mqttAddr, tlsConfig, _, store, publisher, cleanup := setupStack(t, driver)
			defer cleanup()

			deviceID, connectID, connectKey := createDevice(t, apiURL, "it-pkg-inventory")
			agent := connectSimulatedAgent(t, mqttAddr, tlsConfig, connectID, connectKey)
			defer agent.disconnect()
			agent.respondToMonitoringTasks(connectID)
			time.Sleep(300 * time.Millisecond)

			sched := scheduler.New(store, publisher)
			sched.Tasks = []monitor.MonitoringTask{
				{Type: monitor.TypeInstalledPackages, Command: "apk list --installed | cut -d ' ' -f1", Interval: 10 * time.Millisecond},
			}
			sched.Start()
			defer sched.Stop()

			var pkgs []types.DevicePackage
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				resp := apiRequest(t, http.MethodGet, fmt.Sprintf("%s/api/devices/%d/packages", apiURL, deviceID), nil)
				body, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				var parsed struct {
					Packages []types.DevicePackage `json:"packages"`
				}
				if err := json.Unmarshal(body, &parsed); err == nil {
					pkgs = parsed.Packages
				}
				if len(pkgs) == 3 {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			if len(pkgs) != 3 {
				t.Fatalf("expected 3 packages to be recorded, got %+v", pkgs)
			}
			for _, want := range []string{"controller-agent", "controller-agent-bootstrap", "base-files"} {
				found := false
				for _, p := range pkgs {
					if p.Name == want {
						found = true
						break
					}
				}
				if !found {
					t.Errorf("expected package %q in the inventory, got %+v", want, pkgs)
				}
			}
		})
	}
}

// The heartbeat's `bv` field records the bootstrap package version onto the
// device, surfaced as bootstrap_version in the device payload.
func TestEndToEndBootstrapVersionHeartbeat(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, mqttAddr, tlsConfig, _, _, _, cleanup := setupStack(t, driver)
			defer cleanup()

			deviceID, connectID, connectKey := createDevice(t, apiURL, "it-bootstrap-version")
			agent := connectSimulatedAgent(t, mqttAddr, tlsConfig, connectID, connectKey)
			defer agent.disconnect()
			time.Sleep(300 * time.Millisecond)

			payload, _ := json.Marshal(types.AgentHeartbeat{
				Type: "heartbeat", Uptime: 1, Mem: map[string]any{"total": 65536},
				AgentVersion: "1.3.6", BootstrapVersion: "1.0.1",
			})
			agent.client.Publish(config.MQTT_TOPIC_PREFIX+connectID+config.MQTT_TOPIC_TX_HEARTBEAT, 0, false, payload)

			var got string
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				resp := apiRequest(t, http.MethodGet, fmt.Sprintf("%s/api/devices/%d", apiURL, deviceID), nil)
				body, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				var d types.Device
				if json.Unmarshal(body, &d) == nil {
					got = d.BootstrapVersion
				}
				if got == "1.0.1" {
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			if got != "1.0.1" {
				t.Fatalf("expected bootstrap_version 1.0.1 to be recorded, got %q", got)
			}
		})
	}
}
