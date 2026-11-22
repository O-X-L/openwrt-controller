package cleanup

import (
	"log/slog"
	"time"

	"controller/internal/db"
)

// onlineHeartbeatFallbackCheckInterval is short relative to the
// hourly/minute-scale jobs elsewhere in this package - the agent
// heartbeats every 10s, so a device actually going stale is detectable
// quickly, and this is only ever a fallback behind the event-driven
// mqttservice.deviceAuthHook.OnDisconnect signal anyway.
const onlineHeartbeatFallbackCheckInterval = 30 * time.Second

// NewOnlineHeartbeatFallbackJob marks a device offline (Roadmap.md's B11)
// when it's still marked online but has gone quiet for longer than
// timeout - a safety net for a disconnect that mqttservice's OnDisconnect
// hook never cleanly observed (a dead link the MQTT keepalive hasn't timed
// out yet). The offline transition is backdated to the device's own
// LastHeartbeatAt (db.DeviceStore.ListStaleOnlineDevices' selection) rather
// than stamped as "now" - the last moment there's actual evidence the
// device was alive, which is both a more honest history record and, not
// incidentally, exactly what makes this job self-correct after a server
// restart with no special-cased startup logic: every device's
// LastHeartbeatAt is a persisted, absolute timestamp, so a device that
// reconnects within timeout of the restart is never touched (its last real
// heartbeat is still "recent enough"), while one that was already stale
// before the crash - or went offline during the server's own downtime -
// gets caught on this job's very first pass, which cleanup.Runner already
// runs immediately on Start() rather than waiting a full interval.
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
					// Connected but never sent a heartbeat at all (see
					// ListStaleOnlineDevices' doc comment) - fall back to
					// when it connected, still more honest than "now".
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

// NewOnlineTransitionRetentionJob purges closed OnlineTransition rows
// (Roadmap.md's B11 history) older than retention - same hourly cadence
// and "never touch an open/ongoing row" guarantee as
// db.OnlineTransitionStore.DeleteOnlineTransitionsOlderThan's doc comment.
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
