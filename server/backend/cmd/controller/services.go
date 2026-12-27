package main

import (
	"fmt"
	"net/http"
	"time"

	"controller/internal/agent"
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

// startBroker starts the embedded broker, subscribes to every device's tx/* (so reports persist), and
// returns the broker plus the in-process publisher.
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

// startBackgroundJobs starts the monitoring scheduler (Vision.md's "Gathering device-stats") and the
// maintenance runner; returns both for shutdown.
func startBackgroundJobs(store *db.DataStore, publisher mqttservice.Publisher) (*scheduler.Scheduler, *cleanup.Runner) {
	// Publish the backend's monitoring-tasks (see internal/monitor.Tasks) to every onboarded device.
	sched := scheduler.New(store, publisher)
	sched.Start()

	// Background maintenance jobs - see internal/cleanup's package doc. Stats retention is per group
	// each run; task retention is two global durations (short for monitoring, longer for management).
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
		agent.NewUpdateJob(store),
		apkpin.NewJob(store, publisher),
		cleanup.NewFirmwareDownloadTokenCleanupJob(store),
	)
	cleanupRunner.Start()

	return sched, cleanupRunner
}

// startAPIServers starts the HTTPS listeners: admin API/WebUI, the device-facing firmware download
// (always on), and - only with a custom apk repo configured - the repo-file listener. All share one
// server cert. Repo server is nil when no custom repo. Each Serve* starts in the background; a
// bind/TLS error exits from inside those goroutines.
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
