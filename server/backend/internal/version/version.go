// Package version carries the controller's release version, exposed on
// /healthz and shown in the WebUI header so an operator can tell at a glance
// whether a freshly-built image (with its changes/patches) is actually the one
// running.
//
// The version number lives in the VERSION file at the repo's server/backend/,
// kept in sync with CHANGELOG.md (bump both together). The Dockerfiles read it
// at build time and bake it in via -ldflags:
//
//	-ldflags "-X controller/internal/version.Version=$(cat VERSION)"
//
// Version defaults to "dev" for un-versioned local builds (`go run` without
// the ldflags, tests, etc.).
package version

// Version is the controller release version string. See the package comment.
var Version = "dev"
