// Package firmware tracks the latest stable OpenWrt release - fetched from the
// official release index (https://downloads.openwrt.org/.versions.json) on
// startup and then hourly - and classifies each device's reported firmware
// version against it. This is Roadmap.md's B21 "available-update check": a
// derived, per-device status ("up-to-date" / "update-available" / "outdated" /
// "very-old"), computed on read and never stored.
package firmware

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"controller/internal/cleanup"
	"controller/internal/config"
	"controller/internal/httputil"
)

// Status classifies a device's firmware version against the latest stable
// release. StatusUnknown (the zero value) means "not classifiable": the device
// hasn't reported a firmware version, the version isn't a valid OpenWrt
// release, or no stable release has been fetched yet.
type Status string

const (
	StatusUnknown         Status = ""
	StatusUpToDate        Status = "up-to-date"
	StatusUpdateAvailable Status = "update-available"
	StatusOutdated        Status = "outdated"
	StatusVeryOld         Status = "very-old"
)

// Release is the cached snapshot of the OpenWrt release index: the latest
// stable release, the previous (oldstable) one, and the full list of available
// versions (newest first, release-candidates excluded). OldStable may be empty
// (then the "very-old" tier collapses into "outdated").
type Release struct {
	Stable    string
	OldStable string
	Versions  []string
}

// refreshInterval is how often the latest-stable release is re-fetched.
const refreshInterval = time.Hour

// fetchTimeout bounds one HTTP round-trip to the release index.
const fetchTimeout = 30 * time.Second

// maxIndexBytes bounds the release-index body read - the real one is a few
// hundred bytes, so this is just a safety cap against a misbehaving upstream.
const maxIndexBytes = 1 << 20

// current caches the most recently fetched Release (zero value until the first
// successful fetch).
var current atomic.Value

// CurrentRelease returns the most recently fetched Release, or the zero value
// if none has been fetched yet.
func CurrentRelease() Release {
	if v, ok := current.Load().(Release); ok {
		return v
	}
	return Release{}
}

// LatestStable returns the most recently fetched stable OpenWrt release
// (e.g. "25.12.6"), or "" if none has been fetched yet.
func LatestStable() string {
	return CurrentRelease().Stable
}

// Versions returns the cached list of available OpenWrt releases (newest first,
// release-candidates excluded), or nil if none has been fetched yet. The WebUI
// firmware registry offers these when fetching an image for a model.
func Versions() []string {
	return CurrentRelease().Versions
}

// NewUpdateJob returns a cleanup.Job that fetches the OpenWrt release index on
// startup and every refreshInterval, caching the latest stable (and oldstable)
// version for Classify. A failed fetch is logged by the cleanup runner and the
// previous value (if any) is kept, so a transient outage doesn't flap every
// device's status.
func NewUpdateJob() cleanup.Job {
	return cleanup.Job{
		Name:     "firmware-version-refresh",
		Interval: refreshInterval,
		Run:      refresh,
	}
}

// refresh fetches the release index and updates the cached Release.
func refresh() error {
	ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, config.GetOpenWrtVersionsURL(), nil)
	if err != nil {
		return err
	}
	resp, err := httputil.NewClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("openwrt release index returned %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxIndexBytes))
	if err != nil {
		return err
	}

	var index struct {
		Stable       string   `json:"stable_version"`
		OldStable    string   `json:"oldstable_version"`
		VersionsList []string `json:"versions_list"`
	}
	if err := json.Unmarshal(body, &index); err != nil {
		return fmt.Errorf("openwrt release index is not valid JSON: %w", err)
	}
	if index.Stable == "" {
		return errors.New("openwrt release index has no stable_version")
	}
	if _, ok := parseVersion(index.Stable); !ok {
		return fmt.Errorf("openwrt release index stable_version %q is not a valid version", index.Stable)
	}

	current.Store(Release{Stable: index.Stable, OldStable: index.OldStable, Versions: stableVersions(index.VersionsList)})
	slog.Info("firmware: refreshed latest stable release", "stable_version", index.Stable, "oldstable_version", index.OldStable)
	return nil
}

// stableVersions filters the release index's versions_list down to stable
// releases (newest first): it drops release candidates ("25.12.0-rc5") and
// anything empty/unparsable, keeping the order the index already sorts.
func stableVersions(list []string) []string {
	var out []string
	for _, v := range list {
		if v == "" || strings.Contains(v, "-") {
			continue
		}
		if _, ok := parseVersion(v); !ok {
			continue
		}
		out = append(out, v)
	}
	return out
}

// ClassifyDevice classifies deviceVersion against the currently cached
// Release (see Classify).
func ClassifyDevice(deviceVersion string) Status {
	return Classify(deviceVersion, CurrentRelease())
}

// Classify categorizes deviceVersion against the release r:
//
//   - StatusUpToDate: on the stable branch and not behind it (or ahead of it).
//   - StatusUpdateAvailable: on the stable branch, older point release.
//   - StatusOutdated: one branch behind (the oldstable branch).
//   - StatusVeryOld: two or more branches behind.
//   - StatusUnknown: either version missing or not a valid OpenWrt release.
func Classify(deviceVersion string, r Release) Status {
	if deviceVersion == "" || r.Stable == "" {
		return StatusUnknown
	}
	dev, ok := parseVersion(deviceVersion)
	if !ok {
		return StatusUnknown
	}
	stable, ok := parseVersion(r.Stable)
	if !ok {
		return StatusUnknown
	}

	switch compareBranch(dev, stable) {
	case 1:
		// Ahead of the latest stable (shouldn't normally happen) - fine.
		return StatusUpToDate
	case 0:
		if dev.patch < stable.patch {
			return StatusUpdateAvailable
		}
		return StatusUpToDate
	}

	// Older branch than stable: the oldstable branch is one behind ("outdated");
	// anything older is two-or-more behind ("very-old"). If oldstable is
	// missing/unparsable, only "outdated" can be told.
	if old, ok := parseVersion(r.OldStable); ok && compareBranch(dev, old) < 0 {
		return StatusVeryOld
	}
	return StatusOutdated
}

// openwrtVersion is an OpenWrt release parsed from its X.Y.Z form: a branch
// (year.month) plus a point-release number.
type openwrtVersion struct {
	branch [2]int // year, month - e.g. [25, 12]
	patch  int    // point release - e.g. 6
}

// parseVersion parses an OpenWrt release string like "25.12.6". A trailing
// "-rcN"/snapshot suffix is ignored. Returns ok=false for anything that isn't
// two-or-more dot-separated integers.
func parseVersion(s string) (openwrtVersion, bool) {
	if i := strings.IndexByte(s, '-'); i >= 0 {
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 {
		return openwrtVersion{}, false
	}
	v := openwrtVersion{}
	for i := 0; i < 2; i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil {
			return openwrtVersion{}, false
		}
		v.branch[i] = n
	}
	if len(parts) >= 3 {
		n, err := strconv.Atoi(parts[2])
		if err != nil {
			return openwrtVersion{}, false
		}
		v.patch = n
	}
	return v, true
}

// compareBranch compares two versions' branch (year.month) numerically.
func compareBranch(a, b openwrtVersion) int {
	for i := 0; i < len(a.branch); i++ {
		if a.branch[i] != b.branch[i] {
			if a.branch[i] < b.branch[i] {
				return -1
			}
			return 1
		}
	}
	return 0
}
