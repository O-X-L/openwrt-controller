// Package apkpin keeps devices' apk version constraint (their /etc/apk/world
// entry) pinned to the controller's compatibility line (internal/agent.
// ExpectedVersion). A periodic reconciliation job dispatches an apk-pin task
// to any connected device whose stored pin (types.Device.ApkPinVersion,
// recorded by mqttservice when an apk-pin task finishes) differs from
// ExpectedVersion - so a device that was offline when the line changed is
// caught once it reconnects, without re-pinning the whole fleet every tick.
//
// The task changes *only* the pin - it never runs an apk upgrade. Package
// management/upgrades are a separate, planned Roadmap step; this just makes
// sure that whenever that step eventually runs, it installs the controller's
// current compatibility line.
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

// reconcileInterval is how often the reconciliation job checks for devices
// whose pin is stale. The job also runs once immediately at startup. Each pass
// is one indexed query plus a publish to the stale *connected* devices only
// (normally none), so it can be frequent without fleet-scale cost.
const reconcileInterval = 10 * time.Minute

// NewJob returns the periodic cleanup.Job that reconciles devices' apk pin
// against agent.ExpectedVersion.
func NewJob(store *db.DataStore, publisher mqttservice.Publisher) cleanup.Job {
	return cleanup.Job{
		Name:     "apk-pin-reconcile",
		Interval: reconcileInterval,
		Run:      func() error { return reconcile(store, publisher) },
	}
}

// reconcile dispatches an apk-pin task to every connected device whose stored
// pin differs from agent.ExpectedVersion. Idempotent: the agent's
// handle_apk_pin rewrites the same /etc/apk/world entry, so a redundant
// dispatch is a no-op.
func reconcile(store *db.DataStore, publisher mqttservice.Publisher) error {
	devices, err := store.Device.ListDevicesWithStaleApkPin(agent.ExpectedVersion)
	if err != nil {
		return err
	}

	for _, d := range devices {
		// The embedded broker publishes fire-and-forget (QoS 0, no queuing for
		// an offline client) - skip devices that aren't connected; they'll be
		// caught on a later tick once they reconnect.
		if !publisher.IsDeviceConnected(d.ConnectID) {
			continue
		}
		// Only agents that implement handle_apk_pin can act on the task; an
		// older one (or one too old to report a version) would silently drop
		// the `compat` payload and the task would time out.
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
