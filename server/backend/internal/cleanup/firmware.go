package cleanup

import (
	"log/slog"
	"time"

	"controller/internal/db"
)

// firmwareDownloadTokenCheckInterval - tokens are short-lived and normally deleted on use, so only
// abandoned ones accumulate; hourly is plenty.
const firmwareDownloadTokenCheckInterval = time.Hour

// NewFirmwareDownloadTokenCleanupJob purges expired firmware download tokens - a token never used
// (device went offline right after dispatch) would otherwise sit forever.
func NewFirmwareDownloadTokenCleanupJob(store *db.DataStore) Job {
	return Job{
		Name:     "firmware-download-token-cleanup",
		Interval: firmwareDownloadTokenCheckInterval,
		Run: func() error {
			n, err := store.FirmwareImage.DeleteExpiredFirmwareDownloadTokens(time.Now())
			if err != nil {
				return err
			}
			if n > 0 {
				slog.Info("cleanup: purged expired firmware download tokens", "count", n)
			}
			return nil
		},
	}
}
