// Package apkpin keeps devices' apk pin (their /etc/apk/world entry) on the controller's
// compatibility line (agent.ExpectedVersion). A periodic job re-pins only connected devices whose
// stored pin differs, so one that was offline when the line changed is caught on reconnect without
// re-pinning the fleet. It changes only the pin - upgrades are a separate planned Roadmap step; this
// ensures that step installs the current line.
package apkpin

import (
	"encoding/json"
	"log/slog"
	"time"

	"controller/internal/agent"
	"controller/internal/cleanup"
	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/mqttservice"
	"controller/internal/types"
	"controller/internal/util"
)

// reconcileInterval - each pass is one indexed query plus publishes to stale *connected* devices only
// (normally none), so it can be frequent cheaply.
const reconcileInterval = 10 * time.Minute

// NewJob returns the cleanup.Job that reconciles devices' apk pin against agent.ExpectedVersion.
func NewJob(store *db.DataStore, publisher mqttservice.Publisher) cleanup.Job {
	return cleanup.Job{
		Name:     "apk-pin-reconcile",
		Interval: reconcileInterval,
		Run:      func() error { return reconcile(store, publisher) },
	}
}

// reconcile dispatches apk-pin to connected devices whose stored pin differs. Idempotent:
// handle_apk_pin rewrites the same world entry.
func reconcile(store *db.DataStore, publisher mqttservice.Publisher) error {
	devices, err := store.Device.ListDevicesWithStaleApkPin(agent.ExpectedVersion)
	if err != nil {
		return err
	}

	for _, d := range devices {
		// The broker publishes fire-and-forget (QoS 0, no queueing) - skip offline devices; they'll
		// be caught on reconnect.
		if !publisher.IsDeviceConnected(d.ConnectID) {
			continue
		}
		// Only agents implementing handle_apk_pin can act on it; an older one would silently drop the
		// payload and time out.
		if !agent.SupportsApkPin(d.AgentVersion) {
			continue
		}

		taskID := util.GenerateHexID(8)
		payload := types.AgentApkPinPayload{ID: taskID, Compat: agent.ExpectedVersion}
		payloadJSON, err := json.Marshal(payload)
		if err != nil {
			slog.Error("apkpin: failed to build task payload", "error", err)
			continue
		}

		if _, err := store.Task.AddTask(taskID, d.ID, config.TASK_KIND_APK_PIN, string(payloadJSON), ""); err != nil {
			slog.Error("apkpin: failed to store task", "device_id", d.ID, "error", err)
			continue
		}
		if err := publisher.Publish(d.ConnectID, config.TASK_KIND_APK_PIN, string(payloadJSON)); err != nil {
			slog.Error("apkpin: failed to publish task", "device_id", d.ID, "error", err)
		}
	}
	return nil
}
