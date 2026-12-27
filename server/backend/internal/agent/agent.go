// Package agent classifies each device's reported controller-agent version against the release's
// compatibility line - the agent analogue of internal/firmware's update check (Roadmap.md B21): a
// derived per-device status, computed on read, never stored.
//
// ExpectedVersion is the major.minor compatibility line (patch dropped), synced with
// client/package/controller-agent/Makefile's PKG_VERSION; the newest patch is discovered at runtime
// by update.go, and Classify falls back to ExpectedVersion until then.
package agent

import (
	"strconv"
	"strings"
	"sync/atomic"
)

// ExpectedVersion is the controller-agent compatibility line (major.minor of PKG_VERSION in
// client/package/controller-agent/Makefile).
const ExpectedVersion = "1.3"

// ApkPinMinVersion is the oldest agent that understands apk-pin; older ones silently drop the payload
// and never respond.
const ApkPinMinVersion = "1.2.0"

// SupportsApkPin reports whether version understands apk-pin. Empty (agents predating the heartbeat
// `v` field) reports false.
func SupportsApkPin(version string) bool {
	v, ok := parseVersion(version)
	if !ok {
		return false
	}
	min, ok := parseVersion(ApkPinMinVersion)
	if !ok {
		return false
	}
	return compare(v, min) >= 0
}

// compare orders a vs b: -1, 0, or 1, by major, then minor, then patch.
func compare(a, b semver) int {
	if a.major != b.major {
		if a.major < b.major {
			return -1
		}
		return 1
	}
	if a.minor != b.minor {
		if a.minor < b.minor {
			return -1
		}
		return 1
	}
	if a.patch != b.patch {
		if a.patch < b.patch {
			return -1
		}
		return 1
	}
	return 0
}

// Status classifies a device's controller-agent version against ExpectedVersion. StatusUnknown (zero
// value) means unclassifiable: no version reported (older agents don't send the field) or not valid
// dotted-numeric.
type Status string

const (
	StatusUnknown         Status = ""
	StatusUpToDate        Status = "up-to-date"
	StatusUpdateAvailable Status = "update-available"
	StatusOutdated        Status = "outdated"
	StatusVeryOld         Status = "very-old"
	StatusUnsupported     Status = "unsupported"
)

// current caches the latest full version the discovery job confirmed - empty until the first hit.
var current atomic.Value

// LatestVersion returns the latest known-available version, or ""; Classify falls back to
// ExpectedVersion then.
func LatestVersion() string {
	if v, ok := current.Load().(string); ok {
		return v
	}
	return ""
}

// setLatest records the latest known-available version for Classify.
func setLatest(version string) {
	current.Store(version)
}

// currentBootstrap caches the newest controller-agent-bootstrap version the
// discovery job has confirmed in the repo - empty (LatestBootstrapVersion "")
// until the first hit.
var currentBootstrap atomic.Value

// LatestBootstrapVersion returns the newest known-available bootstrap version,
// or "" if none yet.
func LatestBootstrapVersion() string {
	if v, ok := currentBootstrap.Load().(string); ok {
		return v
	}
	return ""
}

// SetLatestBootstrap records the newest known-available bootstrap version.
func SetLatestBootstrap(version string) {
	currentBootstrap.Store(version)
}

// ClassifyBootstrap categorizes deviceVersion against the newest known-available
// bootstrap version: StatusUpToDate (equal or ahead), StatusUpdateAvailable
// (behind), or StatusUnknown (no device version reported, or no latest known
// yet). Unlike Classify there's no compatibility line - the bootstrap is not
// version-pinned, so "behind by any amount" is simply update-available.
func ClassifyBootstrap(deviceVersion string) Status {
	latest := LatestBootstrapVersion()
	if latest == "" {
		return StatusUnknown
	}
	dev, ok := parseVersion(deviceVersion)
	if !ok {
		return StatusUnknown
	}
	want, ok := parseVersion(latest)
	if !ok {
		return StatusUnknown
	}
	if compare(dev, want) >= 0 {
		return StatusUpToDate
	}
	return StatusUpdateAvailable
}

// BootstrapUpToDate reports whether the device's bootstrap package is definitely
// on the newest known-available version. False while no latest is known yet, or
// when the device's version is unreported/invalid - so a caller that needs a
// current bootstrap entry point treats those cases conservatively (not current).
func BootstrapUpToDate(deviceVersion string) bool {
	return LatestBootstrapVersion() != "" && ClassifyBootstrap(deviceVersion) == StatusUpToDate
}

// Classify categorizes deviceVersion against LatestVersion, falling back to ExpectedVersion.
func Classify(deviceVersion string) Status {
	if latest := LatestVersion(); latest != "" {
		return classify(deviceVersion, latest)
	}
	return classify(deviceVersion, ExpectedVersion)
}

// classify categorizes deviceVersion against expected:
//
//   - StatusUpToDate: equal or ahead on the same minor line.
//   - StatusUpdateAvailable: a patch behind (same major.minor).
//   - StatusOutdated: a minor behind (same major).
//   - StatusVeryOld: a major (or more) behind.
//   - StatusUnsupported: a major (or more) ahead - newer than this controller supports.
//   - StatusUnknown: either version missing or not valid dotted-numeric.
func classify(deviceVersion, expected string) Status {
	dev, ok := parseVersion(deviceVersion)
	if !ok {
		return StatusUnknown
	}
	want, ok := parseVersion(expected)
	if !ok {
		return StatusUnknown
	}

	if dev.major != want.major {
		if dev.major > want.major {
			return StatusUnsupported
		}
		return StatusVeryOld
	}
	if dev.minor != want.minor {
		if dev.minor > want.minor {
			return StatusUpToDate
		}
		return StatusOutdated
	}
	if dev.patch < want.patch {
		return StatusUpdateAvailable
	}
	return StatusUpToDate
}

// semver is a parsed dotted numeric version; missing components default to zero.
type semver struct {
	major int
	minor int
	patch int
}

// parseVersion parses a dotted numeric version (1-3 components); a trailing "-r1" suffix is ignored,
// ok=false for non dot-separated integers.
func parseVersion(s string) (semver, bool) {
	if i := strings.IndexByte(s, '-'); i >= 0 {
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 1 || len(parts) > 3 {
		return semver{}, false
	}
	var v semver
	nums := []*int{&v.major, &v.minor, &v.patch}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return semver{}, false
		}
		*nums[i] = n
	}
	return v, true
}
