// Package agent knows the controller-agent package version this controller
// release is *compatible* with, and classifies each device's reported agent
// version against it. This is the agent analogue of internal/firmware's
// "available-update check" (Roadmap.md B21): a derived, per-device status
// ("up-to-date" / "outdated" / "very-old"), computed on read and never stored.
//
// ExpectedVersion is only the major.minor of the apk package version - the
// *compatibility line* (e.g. "1.2" = 1.2.*). Patch releases within that line
// are hotfixes that apk's own version pinning (~1.2) picks up; they are never
// "out of date" from the controller's point of view. Devices on a different
// major.minor line are flagged so they can be re-pinned/upgraded.
//
// Unlike firmware, the expected version is not fetched: the controller and
// the controller-agent ship together from this repo, so it is a build-time
// constant. Keep ExpectedVersion in sync with the apk package's PKG_VERSION
// in client/package/controller-agent/Makefile (drop the patch component).
package agent

import (
	"strconv"
	"strings"
)

// ExpectedVersion is the controller-agent compatibility line (major.minor of
// the apk package's PKG_VERSION in client/package/controller-agent/Makefile)
// this controller release expects devices to be on.
const ExpectedVersion = "1.3"

// ApkPinMinVersion is the oldest controller-agent release that understands the
// apk-pin task (client's handle_apk_pin). The apkpin reconcile job only sends
// that task to devices on this version or newer: an older agent - or one too
// old to report a version at all - would silently drop the `compat` payload
// (it routes on the presence of a `task` command) and never respond, leaving
// the task to time out.
const ApkPinMinVersion = "1.2.0"

// SupportsApkPin reports whether version is new enough to understand the
// apk-pin task. An empty version (agents predating the heartbeat `v` field)
// reports false.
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

// compare orders two semver values: -1 (a < b), 0 (a == b) or 1 (a > b),
// comparing major, then minor, then patch.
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

// Status classifies a device's controller-agent version against
// ExpectedVersion. StatusUnknown (the zero value) means "not classifiable":
// the device hasn't reported a version (older agents don't send the field)
// or the version isn't a valid dotted numeric version.
type Status string

const (
	StatusUnknown         Status = ""
	StatusUpToDate        Status = "up-to-date"
	StatusUpdateAvailable Status = "update-available"
	StatusOutdated        Status = "outdated"
	StatusVeryOld         Status = "very-old"
)

// Classify categorizes deviceVersion against ExpectedVersion - see classify.
func Classify(deviceVersion string) Status {
	return classify(deviceVersion, ExpectedVersion)
}

// classify categorizes deviceVersion against the expected version:
//
//   - StatusUpToDate: equal to (or ahead of) the expected version.
//   - StatusUpdateAvailable: a patch release behind (same major.minor).
//   - StatusOutdated: a minor release behind (same major).
//   - StatusVeryOld: a major release (or more) behind.
//   - StatusUnknown: either version missing or not a valid dotted numeric
//     version.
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
			return StatusUpToDate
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

// semver is a parsed dotted numeric version. Missing components default to
// zero (e.g. "1.2" == "1.2.0").
type semver struct {
	major int
	minor int
	patch int
}

// parseVersion parses a dotted numeric version like "1.2.0" (one to three
// components). A trailing build/prerelease suffix ("-r1") is ignored. Returns
// ok=false for anything that isn't dot-separated integers.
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
