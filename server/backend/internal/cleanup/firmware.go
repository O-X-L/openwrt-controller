package cleanup

import (
	"log/slog"
	"time"

	"controller/internal/db"
)

// firmwareDownloadTokenCheckInterval is how often the job purges expired
// firmware download tokens. Tokens are short-lived (15 min TTL) and normally
// deleted on use, so only abandoned ones accumulate - hourly is plenty.
const firmwareDownloadTokenCheckInterval = time.Hour

// NewFirmwareDownloadTokenCleanupJob purges expired firmware download tokens
// (types.FirmwareDownloadToken). A token is issued when an upgrade is
// dispatched and deleted when the device downloads the image; one that is never
// used (e.g. the device went offline right after dispatch) would otherwise sit
// in the table forever, so the sweep removes rows past their expiry.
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
