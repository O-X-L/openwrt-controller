package cleanup

import (
	"log/slog"
	"time"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/types"
)

// taskRetentionCheckInterval - retention itself (config.GetTaskRetentionHours/GetMonitorTaskRetentionHours)
// is what's user-configurable.
const taskRetentionCheckInterval = time.Hour

// NewTaskRetentionJob purges dispatched-task rows on two schedules: monitoring tasks (high-volume,
// outcome already in stats) after monitorRetention; management tasks (config updates, reboots - worth
// looking back on) after the longer retention. A task row is just a finished exchange's delivery
// record; left unchecked the table grows fast.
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

// purgeTasks deletes tasks of category older than retention.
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

// taskTimeoutSweepCheckInterval is short - a stuck config-update is a critical task (Design.md), so
// it must be flagged promptly, not up to an hour late.
const taskTimeoutSweepCheckInterval = time.Minute

// NewTaskTimeoutSweepJob marks in-progress tasks with no new event within their timeout as timed-out
// - covering a device that crashed, lost connection, or got its rollback stuck. A late real outcome
// still overwrites it (mqttservice.HandleTaskResponse/HandleConfigResponse): the device's own report
// wins. system_upgrade tasks get a longer timeout (upgradeTimeout) - flash+reboot+reinstall
// legitimately takes ~10-20 min.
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
