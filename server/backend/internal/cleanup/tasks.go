package cleanup

import (
	"log/slog"
	"time"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/types"
)

// taskRetentionCheckInterval is how often the job checks for expired
// rows - independent of retention itself (internal/config.
// GetTaskRetentionHours/GetMonitorTaskRetentionHours), which is what's
// actually user-configurable here.
const taskRetentionCheckInterval = time.Hour

// NewTaskRetentionJob purges dispatched-task rows (internal/db's "tasks"
// table) on two different schedules:
//   - monitoring tasks (internal/scheduler's own scheduled tasks) older than
//     monitorRetention - these are high-volume (one row per device per task
//     per tick), and their outcome already lives in the stats table, so only
//     the delivery record is dropped.
//   - management tasks (config updates, ad-hoc commands, reboots) older than
//     retention - kept much longer, since "what was applied when" is worth
//     being able to look back on.
//
// A task row is just the delivery record for one already-finished exchange;
// nothing needs the row itself once it's done. Left unchecked the table grows
// fast: internal/scheduler alone creates one row per internal/monitor.Tasks
// entry per device on every tick, on top of whatever generic/config tasks are
// dispatched on-demand via the public API.
func NewTaskRetentionJob(store *db.DataStore, retention, monitorRetention time.Duration) Job {
	return Job{
		Name:     "task-retention",
		Interval: taskRetentionCheckInterval,
		Run: func() error {
			if err := purgeTasks(store, types.TaskCategoryMonitoring, monitorRetention); err != nil {
				return err
			}
			return purgeTasks(store, types.TaskCategoryManagement, retention)
		},
	}
}

// purgeTasks deletes every task of category older than retention, logging how
// many were removed.
func purgeTasks(store *db.DataStore, category string, retention time.Duration) error {
	cutoff := time.Now().Add(-retention)
	deleted, err := store.Task.DeleteTasksOlderThan(category, cutoff)
	if err != nil {
		return err
	}
	if deleted > 0 {
		slog.Info("cleanup: purged old tasks", "category", category, "deleted", deleted, "cutoff", cutoff)
	}
	return nil
}

// taskTimeoutSweepCheckInterval is deliberately much shorter than the
// hourly retention/stats jobs above - a stuck config-update is exactly the
// kind of thing Design.md calls "one of the most critical tasks", so an
// operator should see it flagged promptly, not up to an hour late.
const taskTimeoutSweepCheckInterval = time.Minute

// NewTaskTimeoutSweepJob marks any task still sitting in one of
// config.TASK_STATUSES_IN_PROGRESS with no new event for at least its
// timeout as config.TASK_STATUS_TIMED_OUT - covers a device that crashed,
// lost connection, or whose own rollback got stuck, none of which would
// otherwise ever produce another event to correct the status. If the
// device's real outcome does eventually arrive, it still overwrites this
// status normally (see mqttservice.HandleTaskResponse/HandleConfigResponse) -
// the device's own report always wins over this absence-based guess.
//
// system_upgrade tasks get their own, longer timeout (upgradeTimeout): a
// firmware flash + reboot + firstboot reinstall legitimately takes ~10-20
// minutes on slow devices, so the shorter generic timeout would mark them
// timed_out while they are still legitimately coming back.
func NewTaskTimeoutSweepJob(store *db.DataStore, timeout, upgradeTimeout time.Duration) Job {
	return Job{
		Name:     "task-timeout-sweep",
		Interval: taskTimeoutSweepCheckInterval,
		Run: func() error {
			cutoff := time.Now().Add(-timeout)
			n, err := store.Task.MarkStuckTasksTimedOut(config.TASK_STATUSES_IN_PROGRESS, cutoff)
			if err != nil {
				return err
			}
			upgradeCutoff := time.Now().Add(-upgradeTimeout)
			upN, err := store.Task.MarkStuckUpgradeTasksTimedOut(config.TASK_STATUSES_IN_PROGRESS, upgradeCutoff)
			if err != nil {
				return err
			}
			if n > 0 || upN > 0 {
				slog.Info("cleanup: marked stuck tasks as timed out",
					"count", n, "upgrade_count", upN,
					"cutoff", cutoff, "upgrade_cutoff", upgradeCutoff)
			}
			return nil
		},
	}
}
