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

// main runs the whole OpenWRT Controller server-side stack - the public
// HTTP API, the embedded MQTT broker and the background jobs - as a single
// process/binary. There is no internal HTTP hop between them anymore (see
// CHANGELOG): the API's task/config handlers hand a payload straight to the
// broker in-process via mqttservice.LocalPublisher.
//
// main itself stays tiny: it installs the process-wide JSON log handler,
// wires signal handling, and delegates to run. Every startup step lives in
// the sibling files (database.go, pki.go, services.go), each returning an
// error whose message is actionable enough to print and exit on - the
// distinction between the specific "no user yet / bad hash" cases and a
// generic failure is made where the failure is detected, not here.
func main() {
	if hasVersionFlag(os.Args[1:]) {
		fmt.Println(version.Version)
		return
	}

	// Load an optional config env-file (-c/--config <path>) before any config
	// is read, so its values become available to the whole stack. The controller
	// reads all of its settings from the environment, so this is the CLI
	// alternative to systemd's EnvironmentFile or shell-sourcing a file.
	if err := loadEnvFileFromArgs(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	printBanner()

	// One JSON handler for the whole process, set as the slog default so
	// every package's slog.Info/Warn/Error call (and the embedded MQTT
	// broker's own internal logging, see mqttservice.NewEmbeddedBroker)
	// emits the same structured, one-line-per-event format - a log
	// pipeline downstream doesn't need to parse two different styles out
	// of the same stdout stream.
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := run(ctx); err != nil {
		slog.Error(err.Error())
		os.Exit(1)
	}
}

// printBanner writes the project banner to stdout on every normal startup -
// a quick, human-readable identity line (name, version, license, repo) before
// the JSON log stream takes over.
func printBanner() {
	fmt.Println("OpenWRT Controller (Community Project)")
	fmt.Printf(" > Version: %s\n", version.Version)
	fmt.Println(" > License: GPLv3 (FOSS)")
	fmt.Println(" > Source Code: https://github.com/O-X-L/openwrt-controller, https://codeberg.org/OXL/openwrt-controller")
}

// hasVersionFlag reports whether the command line contains a -version or
// --version flag, so starting the binary with either prints the baked-in
// release version (controller/internal/version.Version) and exits before any
// startup work happens.
func hasVersionFlag(args []string) bool {
	for _, arg := range args {
		if arg == "-v" || arg == "-version" || arg == "--version" {
			return true
		}
	}
	return false
}

// run assembles the whole stack (store, PKI, broker, jobs, HTTP servers),
// blocks until ctx is cancelled (SIGINT/SIGTERM), then shuts everything
// down together under one signal - the API and repo listeners first, then
// the scheduler, cleanup jobs and the embedded broker.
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
