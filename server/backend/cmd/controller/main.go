package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"controller/internal/version"
)

// main runs the whole server-side stack - HTTP API, embedded MQTT broker and background jobs - as
// one process, with no internal HTTP hop (see CHANGELOG): the API hands payloads straight to the
// broker via mqttservice.LocalPublisher. main stays tiny: install the JSON log handler, wire signals,
// delegate to run; each startup step lives in a sibling file and returns an actionable error.
func main() {
	if hasVersionFlag(os.Args[1:]) {
		fmt.Println(version.Version)
		return
	}

	// Load an optional config env-file before any config is read, so its values reach the whole stack.
	if err := loadEnvFileFromArgs(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	printBanner()

	// One JSON handler as the slog default so every package (and the broker's own logging) emits the
	// same one-line-per-event format - downstream log pipelines parse one style.
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil {
		slog.Error(err.Error())
		os.Exit(1)
	}
}

// printBanner writes the identity banner (name, version, license, repo) before the JSON log stream
// takes over.
func printBanner() {
	fmt.Println("OpenWRT Controller (Community Project)")
	fmt.Printf(" > Version: %s\n", version.Version)
	fmt.Println(" > License: GPLv3 (FOSS)")
	fmt.Println(" > Source Code: https://github.com/O-X-L/openwrt-controller, https://codeberg.org/OXL/openwrt-controller")
}

// hasVersionFlag reports whether args ask for the version (-v/-version/--version).
func hasVersionFlag(args []string) bool {
	for _, arg := range args {
		if arg == "-v" || arg == "-version" || arg == "--version" {
			return true
		}
	}
	return false
}

// run assembles the whole stack, blocks until ctx is cancelled, then shuts down: API/repo listeners
// first, then scheduler, cleanup jobs and broker.
func run(ctx context.Context) error {
	if err := validateRequiredEnv(); err != nil {
		return err
	}

	store, closeDB, err := initStore()
	if err != nil {
		return err
	}
	defer closeDB()

	if err := ensurePKI(); err != nil {
		return err
	}

	ca, clientCertDir, rootCACertPEM, err := loadPKI()
	if err != nil {
		return err
	}

	broker, publisher, err := startBroker(store)
	if err != nil {
		return err
	}

	sched, cleanupRunner := startBackgroundJobs(store, publisher)

	apiSrv, firmwareSrv, repoSrv := startAPIServers(store, ca, clientCertDir, rootCACertPEM, publisher)

	<-ctx.Done()
	slog.Info("shutting down")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := apiSrv.Shutdown(shutdownCtx); err != nil {
		slog.Error("API server forced to shutdown", "error", err)
	}
	if err := firmwareSrv.Shutdown(shutdownCtx); err != nil {
		slog.Error("firmware download server forced to shutdown", "error", err)
	}
	if repoSrv != nil {
		if err := repoSrv.Shutdown(shutdownCtx); err != nil {
			slog.Error("repo server forced to shutdown", "error", err)
		}
	}

	sched.Stop()
	cleanupRunner.Stop()
	broker.Disconnect()
	slog.Info("exiting gracefully")
	return nil
}
