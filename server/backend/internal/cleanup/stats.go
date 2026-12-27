package cleanup

import (
	"log/slog"
	"time"

	"controller/internal/db"
)

// statsRetentionCheckInterval - retention itself (how old a row must be) is resolved per group each
// run and is what's user-configurable.
const statsRetentionCheckInterval = time.Hour

// NewStatsRetentionJob purges device-stats rows (one per monitoring-task response per device, every
// 60s) older than each group's resolved retention - left unchecked the table grows forever.
// Retention is per group, resolved each run, and runtime-changeable via the API.
func NewStatsRetentionJob(store *db.DataStore) Job {
	return Job{
		Name:     "stats-retention",
		Interval: statsRetentionCheckInterval,
		Run: func() error {
			groups, err := store.Group.ListGroups()
			if err != nil {
				return err
			}

			var totalDeleted int64
			for _, g := range groups {
				effective, err := store.GeneralSettings.ResolveEffectiveSettings(g.ID)
				if err != nil {
					return err
				}
				cutoff := time.Now().Add(-time.Duration(effective.StatsRetentionHours) * time.Hour)
				deleted, err := store.Stat.DeleteStatsOlderThanForGroup(g.ID, cutoff)
				if err != nil {
					return err
				}
				totalDeleted += deleted
			}
			if totalDeleted > 0 {
				slog.Info("cleanup: purged old stats", "deleted", totalDeleted)
			}
			return nil
		},
	}
}
