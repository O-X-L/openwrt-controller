// Package version carries the controller's release version, shown on /healthz and in the WebUI
// header. The number lives in server/backend/VERSION (kept in sync with CHANGELOG.md) and is baked in
// at build time via -ldflags:
//
//	-ldflags "-X controller/internal/version.Version=$(cat VERSION)"
//
// It defaults to "dev" for un-versioned local builds.
package version

// Version is the controller release version string.
var Version = "dev"
