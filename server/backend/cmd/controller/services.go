package main

import (
	"fmt"
	"net/http"
	"time"

	"controller/internal/apiserver"
	"controller/internal/apkpin"
	"controller/internal/cleanup"
	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/firmware"
	"controller/internal/mqttservice"
	"controller/internal/pki"
	"controller/internal/scheduler"
	"controller/internal/statrollup"
	"controller/internal/wifistats"
)

// startBroker starts the embedded MQTT broker, subscribes it to every
// device's tx/* topics (so it persists what devices report), and returns the
// broker (for shutdown) plus the in-process publisher the API hands tasks to.
func startBroker(store *db.DataStore) (*mqttservice.EmbeddedBroker, mqttservice.Publisher, error) {
	broker, err := mqttservice.NewEmbeddedBroker(store)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to start embedded MQTT broker: %w", err)
	}

	svc := mqttservice.NewService(broker, store)
	if err := svc.Subscribe(); err != nil {
		return nil, nil, fmt.Errorf("failed to subscribe to broker topics: %w", err)
	}

	return broker, mqttservice.NewLocalPublisher(broker), nil
}

// startBackgroundJobs starts the monitoring scheduler (Vision.md's "Gathering
// device-stats") and the maintenance-job runner, both ticking independently
// in the background. Returns both so run can stop them on shutdown.
func startBackgroundJobs(store *db.DataStore, publisher mqttservice.Publisher) (*scheduler.Scheduler, *cleanup.Runner) {
	// Periodically publish the backend's own monitoring-tasks (cpu-load /
	// ram-usage / diskspace-usage-main/-tmp, see internal/monitor.Tasks) to
	// every onboarded device.
	sched := scheduler.New(store, publisher)
	sched.Start()

	// Background maintenance jobs - see internal/cleanup's package doc for
	// why this is kept generic/extensible rather than stats-specific. Stats
	// retention is resolved per group on every run (see
	// cleanup.NewStatsRetentionJob); task retention is two global durations -
	// a short one for monitoring tasks, a longer one for management tasks.
	taskRetention := time.Duration(config.GetTaskRetentionHours()) * time.Hour
	monitorTaskRetention := time.Duration(config.GetMonitorTaskRetentionHours()) * time.Hour
	taskTimeout := time.Duration(config.GetTaskTimeoutSeconds()) * time.Second
	upgradeTaskTimeout := time.Duration(config.GetUpgradeTaskTimeoutSeconds()) * time.Second
	onlineHeartbeatTimeout := time.Duration(config.GetOnlineHeartbeatTimeoutSeconds()) * time.Second
	onlineHistoryRetention := time.Duration(config.GetOnlineHistoryRetentionHours()) * time.Hour
	wifiClientsRetention := time.Duration(config.GetWifiClientsRetentionHours()) * time.Hour
	wifiStatsRetention := time.Duration(config.GetWifiStatsRetentionHours()) * time.Hour
	cleanupRunner := cleanup.New(
		cleanup.NewStatsRetentionJob(store),
		cleanup.NewTaskRetentionJob(store, taskRetention, monitorTaskRetention),
		cleanup.NewTaskTimeoutSweepJob(store, taskTimeout, upgradeTaskTimeout),
		cleanup.NewOnlineHeartbeatFallbackJob(store, onlineHeartbeatTimeout),
		cleanup.NewOnlineTransitionRetentionJob(store, onlineHistoryRetention),
		statrollup.NewRollupJob(store),
		statrollup.NewRetentionJob(store, "5m", statrollup.RetentionFor("5m")),
		statrollup.NewRetentionJob(store, "1h", statrollup.RetentionFor("1h")),
		statrollup.NewRetentionJob(store, "1d", statrollup.RetentionFor("1d")),
		wifistats.NewRollupJob(store),
		wifistats.NewStatsRetentionJob(store, wifiStatsRetention),
		wifistats.NewClientsRetentionJob(store, wifiClientsRetention),
		firmware.NewUpdateJob(),
		apkpin.NewJob(store, publisher),
		cleanup.NewFirmwareDownloadTokenCleanupJob(store),
	)
	cleanupRunner.Start()

	return sched, cleanupRunner
}

// startAPIServers starts the three HTTPS listeners - the admin API/WebUI, the
// dedicated device-facing firmware-download listener (always on), and - only
// when a custom/local apk repository is configured (OWC_REPO_URL via env, or a
// repo_url DB override) - the repo-file listener. All three reuse the same
// server certificate. It returns them for run's shutdown step; the repo server
// is nil when no custom repo is configured. Each Serve* call starts in the
// background and returns immediately; a bind/TLS error makes the process exit
// from inside those goroutines (see apiserver.Serve / ServeRepo /
// ServeFirmwareDownload).
func startAPIServers(store *db.DataStore, ca *pki.CA, clientCertDir, rootCACertPEM string, publisher mqttservice.Publisher) (*http.Server, *http.Server, *http.Server) {
	apiSrv := apiserver.NewServer(store, ca, clientCertDir, rootCACertPEM, publisher)
	httpSrv := apiSrv.Serve(config.GetWebListener(), config.GetTLSCert(), config.GetTLSKey())

	firmwareSrv := apiserver.ServeFirmwareDownload(config.GetFirmwareListener(), config.GetTLSCert(), config.GetTLSKey(), store)

	var repoSrv *http.Server
	if db.IsRepoURLConfigured(store.GlobalSystemSettings) {
		repoSrv = apiserver.ServeRepo(config.GetRepoListener(), config.GetTLSCert(), config.GetTLSKey(), config.GetRepoDir())
	}

	return httpSrv, firmwareSrv, repoSrv
}
