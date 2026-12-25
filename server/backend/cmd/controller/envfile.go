package main

import (
	"fmt"
	"os"
	"strings"
)

// loadEnvFileFromArgs scans args for a -c/--config flag (the path as
// the next argument, or after "=") and, when found, loads that file into the
// process environment. The controller's config is otherwise read from the
// environment, so this is the CLI alternative to systemd's EnvironmentFile or
// shell-sourcing a file - e.g. `controller --config ~/.config/openwrt-controller/config`.
func loadEnvFileFromArgs(args []string) error {
	path := ""
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-c" || arg == "--config":
			if i+1 >= len(args) {
				return fmt.Errorf("%s requires a path", arg)
			}
			path = args[i+1]
			i++
		case strings.HasPrefix(arg, "--config="):
			path = strings.TrimPrefix(arg, "--config=")
		case strings.HasPrefix(arg, "-c="):
			path = strings.TrimPrefix(arg, "-c=")
		}
	}
	if path == "" {
		return nil
	}
	return loadEnvFile(path)
}

// loadEnvFile reads path as KEY=VALUE lines (the same systemd
// EnvironmentFile shape the docs describe) and applies each to the process
// environment. Blank lines and lines starting with "#" are ignored, as are
// lines without a "=". A variable already present in the environment is never
// overwritten - the env-file is a fallback for values not set directly,
// matching the "an explicitly-set env var always wins" convention.
func loadEnvFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read env-file: %w", err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if _, exists := os.LookupEnv(key); exists {
			continue
		}
		os.Setenv(key, value)
	}
	return nil
}
