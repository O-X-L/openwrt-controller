package cleanup

import (
	"log/slog"
	"time"

	"controller/internal/db"
)

// statsRetentionCheckInterval is how often the job checks for expired
// rows - independent of retention itself (how old a row must be before
// it's purged), which is resolved per group on every run (see
// db.GeneralSettingsStore.ResolveEffectiveSettings) and is what's actually
// user-configurable here.
const statsRetentionCheckInterval = time.Hour

// NewStatsRetentionJob purges every device-stats row (internal/monitor,
// written by internal/scheduler + mqttservice.HandleTaskResponse) recorded
// more than a group's own resolved retention ago - see Vision.md's
// "Gathering device-stats": left unchecked, that table grows forever (one
// row per monitoring-task response per device, every 60s).
//
// Retention is resolved per group, on every run - not a single fixed
// duration baked in at startup - since it's now a GeneralSettings field
// that can be overridden per group (internal/db.GeneralSettingsStore.
// ResolveEffectiveSettings) and can change at runtime via the API.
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
