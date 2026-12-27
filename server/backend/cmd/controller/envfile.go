package main

import (
	"fmt"
	"os"
	"strings"
)

// loadEnvFileFromArgs scans args for -c/--config (path as next arg or after "=") and loads that file
// into the environment - the CLI alternative to systemd's EnvironmentFile.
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

// loadEnvFile applies path's KEY=VALUE lines (systemd EnvironmentFile shape) to the environment;
// blank/#-comment/valueless lines are ignored. An existing env var is never overwritten - the file
// is a fallback, matching "explicitly-set env wins".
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
