package cleanup

import (
	"log/slog"
	"time"

	"controller/internal/db"
)

// onlineHeartbeatFallbackCheckInterval is short because agents heartbeat every 10s; this is only a
// fallback behind mqttservice's OnDisconnect signal.
const onlineHeartbeatFallbackCheckInterval = 30 * time.Second

// NewOnlineHeartbeatFallbackJob marks a still-online device offline (Roadmap.md's B11) once it's
// been quiet past timeout - a safety net when mqttservice's OnDisconnect never fires (dead link the
// MQTT keepalive hasn't timed out). The transition is backdated to LastHeartbeatAt (the last evidence
// of life) rather than "now", which also makes the job self-correct after a restart with no special
// startup logic: a device that reconnects within timeout is untouched, one already stale is caught on
// the first pass (Runner runs immediately on Start).
func NewOnlineHeartbeatFallbackJob(store *db.DataStore, timeout time.Duration) Job {
	return Job{
		Name:     "online-heartbeat-fallback",
		Interval: onlineHeartbeatFallbackCheckInterval,
		Run: func() error {
			cutoff := time.Now().Add(-timeout)
			stale, err := store.Device.ListStaleOnlineDevices(cutoff)
			if err != nil {
				return err
			}

			for _, dev := range stale {
				wentOfflineAt := dev.LastHeartbeatAt
				if wentOfflineAt == nil {
				// Never heartbeated (see ListStaleOnlineDevices' doc comment) - fall back to when it
				// connected, more honest than "now".
					wentOfflineAt = dev.LastOnlineChangeAt
				}
				if wentOfflineAt == nil {
					now := time.Now()
					wentOfflineAt = &now
				}

				if err := store.Device.SetDeviceOffline(dev.ConnectID, *wentOfflineAt); err != nil {
					slog.Error("cleanup: failed to mark stale device offline", "connect_id", dev.ConnectID, "error", err)
					continue
				}
				slog.Warn("cleanup: marked device offline (no heartbeat within timeout)", "connect_id", dev.ConnectID, "went_offline_at", wentOfflineAt, "timeout", timeout)
			}
			return nil
		},
	}
}

// NewOnlineTransitionRetentionJob purges closed OnlineTransition rows (B11 history) older than
// retention - same "never touch an open row" guarantee as the store's doc comment.
func NewOnlineTransitionRetentionJob(store *db.DataStore, retention time.Duration) Job {
	return Job{
		Name:     "online-transition-retention",
		Interval: taskRetentionCheckInterval,
		Run: func() error {
			cutoff := time.Now().Add(-retention)
			deleted, err := store.OnlineTransition.DeleteOnlineTransitionsOlderThan(cutoff)
			if err != nil {
				return err
			}
			if deleted > 0 {
				slog.Info("cleanup: purged old online-transitions", "deleted", deleted, "cutoff", cutoff)
			}
			return nil
		},
	}
}
