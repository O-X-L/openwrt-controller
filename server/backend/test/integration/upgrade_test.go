//go:build integration

package integration

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/types"
)

// registerFirmwareImage writes a fake firmware image to a temp file and
// registers it in the controller's cache, returning the stored row. The file
// must exist on disk (HandleUpgrade re-verifies it against the stored sha256).
func registerFirmwareImage(t *testing.T, store *db.DataStore, model, version string) types.FirmwareImage {
	t.Helper()
	content := []byte("fake-firmware-image-content")
	sum := sha256.Sum256(content)
	path := filepath.Join(t.TempDir(), "fw.bin")
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatalf("failed to write the fake firmware image: %v", err)
	}
	img, err := store.FirmwareImage.CreateFirmwareImage(types.FirmwareImage{
		Model:     model,
		Version:   version,
		Source:    types.FirmwareSourceUploaded,
		SHA256:    hex.EncodeToString(sum[:]),
		SizeBytes: int64(len(content)),
		FilePath:  path,
		CachedAt:  time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("failed to register the firmware image: %v", err)
	}
	return img
}

func postUpgrade(t *testing.T, apiURL string, deviceID, imageID int) *http.Response {
	t.Helper()
	body, _ := json.Marshal(types.SystemUpgradeRequest{ImageID: imageID})
	return apiRequest(t, http.MethodPost, fmt.Sprintf("%s/api/devices/%d/upgrade", apiURL, deviceID), body)
}

// pollTaskStatus polls GET /api/tasks/{task_id} until the task reaches a
// specific status (which need not be terminal - "upgrading" is in-progress).
func pollTaskStatus(t *testing.T, apiURL, taskID, wantStatus string) types.Task {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	var last types.Task
	for time.Now().Before(deadline) {
		resp, err := testHTTPClient.Get(fmt.Sprintf("%s/api/tasks/%s", apiURL, taskID))
		if err == nil && resp.StatusCode == http.StatusOK {
			var task types.Task
			if derr := json.NewDecoder(resp.Body).Decode(&task); derr == nil {
				last = task
				if task.Status == wantStatus {
					resp.Body.Close()
					return task
				}
			}
			resp.Body.Close()
		} else if resp != nil {
			resp.Body.Close()
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("task %s never reached status %q in time (last: %q)", taskID, wantStatus, last.Status)
	return types.Task{}
}

// getTaskStatus reads the current status of a task.
func getTaskStatus(t *testing.T, apiURL, taskID string) string {
	t.Helper()
	resp, err := testHTTPClient.Get(fmt.Sprintf("%s/api/tasks/%s", apiURL, taskID))
	if err != nil {
		t.Fatalf("failed to GET task %s: %v", taskID, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET task %s: status %d", taskID, resp.StatusCode)
	}
	var task types.Task
	if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
		t.Fatalf("failed to decode task %s: %v", taskID, err)
	}
	return task.Status
}

// TestEndToEndFirmwareUpgrade runs the whole upgrade flow end-to-end against
// the real apiserver + embedded broker + a simulated agent: dispatch, the
// agent's granular events driving the task to "upgrading", and completion via
// the device reconnecting with the target firmware version in its heartbeat.
func TestEndToEndFirmwareUpgrade(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, mqttAddr, tlsConfig, _, store, _, cleanup := setupStack(t, driver)
			defer cleanup()

			deviceID, connectID, connectKey := createDevice(t, apiURL, "it-upgrade")
			if err := store.Device.UpdateDeviceModel(deviceID, "OWRT-Controller Test AP (DSA, 1 NIC)"); err != nil {
				t.Fatalf("failed to link the model: %v", err)
			}
			img := registerFirmwareImage(t, store, "OWRT-Controller Test AP (DSA, 1 NIC)", "25.12.7")

			agent := connectSimulatedAgent(t, mqttAddr, tlsConfig, connectID, connectKey)
			defer agent.disconnect()
			agent.respondToUpgradeTasks(connectID)
			// The device reports its pre-upgrade firmware version in every real
			// heartbeat, so the server knows the "old" version before dispatch.
			agent.publishFirmwareHeartbeat(connectID, "25.12.6")
			time.Sleep(300 * time.Millisecond)

			resp := postUpgrade(t, apiURL, deviceID, img.ID)
			if resp.StatusCode != http.StatusCreated {
				body := make([]byte, 512)
				n, _ := resp.Body.Read(body)
				resp.Body.Close()
				t.Fatalf("expected 201 dispatching the upgrade, got %d: %s", resp.StatusCode, body[:n])
			}
			var task types.Task
			if err := json.NewDecoder(resp.Body).Decode(&task); err != nil {
				resp.Body.Close()
				t.Fatalf("failed to decode the upgrade task: %v", err)
			}
			resp.Body.Close()

			// The agent's "apply" (going-down) event flips the task to "upgrading".
			pollTaskStatus(t, apiURL, task.TaskID, config.TASK_STATUS_UPGRADING)

			// A heartbeat still reporting the pre-upgrade version while the device
			// is flashing must NOT resolve the task to "failed" (the agent reads
			// `fw` once at startup, so it only changes after the reboot).
			agent.publishFirmwareHeartbeat(connectID, "25.12.6")
			time.Sleep(500 * time.Millisecond)
			if got := getTaskStatus(t, apiURL, task.TaskID); got != config.TASK_STATUS_UPGRADING {
				t.Fatalf("a pre-upgrade-version heartbeat during the flash wrongly moved the task to %q", got)
			}

			// The device reconnects on the target firmware version -> finished.
			agent.publishFirmwareHeartbeat(connectID, "25.12.7")
			final := pollUntilTerminal(t, apiURL, task.TaskID)
			if final.Status != config.TASK_STATUS_FINISHED {
				t.Fatalf("expected the upgrade to finish, got %q", final.Status)
			}
		})
	}
}

// TestEndToEndFirmwareUpgradeRefusesWhileActive proves the backend rejects a
// second upgrade for a device that already has one in flight (rather than only
// the agent's own lock rejecting it).
func TestEndToEndFirmwareUpgradeRefusesWhileActive(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, mqttAddr, tlsConfig, _, store, _, cleanup := setupStack(t, driver)
			defer cleanup()

			deviceID, connectID, connectKey := createDevice(t, apiURL, "it-upgrade-guard")
			if err := store.Device.UpdateDeviceModel(deviceID, "OWRT-Controller Test AP (DSA, 1 NIC)"); err != nil {
				t.Fatalf("failed to link the model: %v", err)
			}
			img := registerFirmwareImage(t, store, "OWRT-Controller Test AP (DSA, 1 NIC)", "25.12.7")

			agent := connectSimulatedAgent(t, mqttAddr, tlsConfig, connectID, connectKey)
			defer agent.disconnect()
			agent.respondToUpgradeTasks(connectID)
			time.Sleep(300 * time.Millisecond)

			resp := postUpgrade(t, apiURL, deviceID, img.ID)
			resp.Body.Close()
			if resp.StatusCode != http.StatusCreated {
				t.Fatalf("expected 201 for the first upgrade, got %d", resp.StatusCode)
			}

			resp2 := postUpgrade(t, apiURL, deviceID, img.ID)
			resp2.Body.Close()
			if resp2.StatusCode != http.StatusConflict {
				t.Fatalf("expected 409 for a second upgrade while one is active, got %d", resp2.StatusCode)
			}
		})
	}
}
