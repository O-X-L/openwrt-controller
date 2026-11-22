package apiserver

import (
	"os"
	"time"

	"controller/internal/version"
)

// startedAt is when this process started.
var startedAt = time.Now().UTC()

// builtAt is when the running binary file was written - for a Docker image,
// the moment its build stage produced it - or "" if it cannot be told. Together
// with startedAt it lets one `curl /healthz` answer "is this the build I think
// it is?" (an old container still answering on the port is otherwise
// indistinguishable from a new one).
func builtAt() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	info, err := os.Stat(exe)
	if err != nil {
		return ""
	}
	return info.ModTime().UTC().Format(time.RFC3339)
}

// healthResponse is the body of GET /healthz. "status":"ok" stays as it was:
// scripts wait for exactly that string.
func healthResponse() map[string]string {
	return map[string]string{
		"status":     "ok",
		"version":    version.Version,
		"started_at": startedAt.Format(time.RFC3339),
		"built_at":   builtAt(),
	}
}
