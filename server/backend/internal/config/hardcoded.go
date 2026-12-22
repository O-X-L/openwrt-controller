package config

import "time"

const (
	HEADER_AUTHORIZATION = "Authorization"

	// HEADER_CSRF_TOKEN is the anti-CSRF header a browser session
	// (COOKIE_SESSION) must present on every mutating request - not needed
	// for a raw "Authorization: Bearer <token>" call, since only a script
	// that explicitly sets it can send that header at all (a cookie, by
	// contrast, is sent automatically by the browser on any cross-site
	// request, which is exactly what CSRF protection guards against).
	HEADER_CSRF_TOKEN = "X-CSRF-Token"

	// COOKIE_SESSION (HttpOnly) and COOKIE_CSRF (JS-readable) are set
	// together by POST /a/session (internal/apiserver/auth) - see
	// types.Session's doc comment.
	COOKIE_SESSION = "sid"
	COOKIE_CSRF    = "csrf"

	// MQTT topic layout - must stay in sync with client/package/controller-agent/files/usr/sbin/controller-agent.lua
	MQTT_TOPIC_PREFIX              = "openwrt/"
	MQTT_TOPIC_RX_TASK             = "/rx/task"
	MQTT_TOPIC_RX_CONFIG           = "/rx/config"
	MQTT_TOPIC_RX_UPGRADE          = "/rx/upgrade"
	MQTT_TOPIC_TX_TASK_RESPONSE    = "/tx/task_response"
	MQTT_TOPIC_TX_CONFIG_RESPONSE  = "/tx/config_response"
	MQTT_TOPIC_TX_UPGRADE_RESPONSE = "/tx/upgrade_response"
	MQTT_TOPIC_TX_HEARTBEAT        = "/tx/heartbeat"

	// Subscription wildcards used by the mqtt-service
	MQTT_SUB_TASK_RESPONSE    = MQTT_TOPIC_PREFIX + "+" + MQTT_TOPIC_TX_TASK_RESPONSE
	MQTT_SUB_CONFIG_RESPONSE  = MQTT_TOPIC_PREFIX + "+" + MQTT_TOPIC_TX_CONFIG_RESPONSE
	MQTT_SUB_UPGRADE_RESPONSE = MQTT_TOPIC_PREFIX + "+" + MQTT_TOPIC_TX_UPGRADE_RESPONSE
	MQTT_SUB_HEARTBEAT        = MQTT_TOPIC_PREFIX + "+" + MQTT_TOPIC_TX_HEARTBEAT

	TASK_KIND_GENERIC = "generic"
	TASK_KIND_CONFIG  = "config"

	// TASK_KIND_APK_PIN is a dedicated task type that re-pins a device's apk
	// version constraint (/etc/apk/world's controller-agent entry) to a new
	// compatibility line - dispatched by internal/apkpin after a controller
	// upgrade. Delivered over the same rx/task topic as TASK_KIND_GENERIC; the
	// agent routes it to its dedicated handle_apk_pin handler.
	TASK_KIND_APK_PIN = "apk_pin"

	// TASK_KIND_SYSTEM_UPGRADE is a dedicated task type for firmware upgrades,
	// delivered over its own rx/upgrade topic.
	TASK_KIND_SYSTEM_UPGRADE = "system_upgrade"

	TASK_STATUS_QUEUED     = "queued"
	TASK_STATUS_DISPATCHED = "dispatched"

	// TASK_STATUS_RECEIVED is config-update-only: the agent acknowledged
	// receipt (its "rcv" event) but has not yet sent "start" - it is still
	// running its pre-update verification, which can take a while (e.g. the
	// ping check retrying). Without it a config update stuck in that phase
	// would look the same as one never delivered ("dispatched").
	TASK_STATUS_RECEIVED = "received"

	TASK_STATUS_STARTED   = "started"
	TASK_STATUS_VERIFYING = "verifying"

	// TASK_STATUS_UPGRADING is system-upgrade-only: the agent has reported it
	// is flashing and going down. It is terminal only by observation - the
	// device reconnects and its firmware version is compared to the target
	// (mqttservice) to become finished/failed, or the timeout sweep marks it
	// timed_out if it never comes back.
	TASK_STATUS_UPGRADING = "upgrading"

	TASK_STATUS_FINISHED  = "finished"
	TASK_STATUS_FAILED    = "failed"
	TASK_STATUS_TIMED_OUT = "timed_out"

	// TASK_STATUS_FAILED_ROLLED_BACK is config-update-only: the update
	// itself failed (apply or verify), but the agent's automatic rollback
	// succeeded, restoring the device to its previous known-good config -
	// distinct from TASK_STATUS_FAILED, where either the rollback itself
	// also failed or no rollback was ever attempted (see
	// controller-agent.lua's config_update_verify_rollback).
	TASK_STATUS_FAILED_ROLLED_BACK = "failed_rolled_back"

	// MaxGroupDepth counts "global" as depth 1 and "default" (its direct
	// child) as depth 2, leaving 8 further levels for user-created groups.
	// A fixed constant for now (Roadmap.md's B5), not env-tunable.
	MaxGroupDepth = 10

	// SessionIdleTimeout is how long a browser session (types.Session)
	// stays valid since it was created - there is no rotation mechanism
	// yet (unlike server/example's hourly session-token rotation), a fixed
	// expiry is enough for a single admin user; add rotation if/when real
	// multi-user sessions need it.
	SessionIdleTimeout = 24 * time.Hour

	// FirmwareDownloadTokenTTL is how long an issued single-use firmware
	// download token stays valid.
	FirmwareDownloadTokenTTL = 15 * time.Minute

	// FIRMWARE_DOWNLOAD_URL_PATH is the URL path, on the dedicated device-facing
	// firmware listener, under which devices fetch cached firmware images (the
	// single-use token is appended after it).
	FIRMWARE_DOWNLOAD_URL_PATH = "/fwdl/"
)

// TASK_STATUSES_IN_PROGRESS is every status a task can hold before it
// reaches a terminal one - the canonical definition of "not done yet",
// used by internal/cleanup's task-timeout-sweep job to find tasks stuck
// mid-flight.
var TASK_STATUSES_IN_PROGRESS = []string{TASK_STATUS_QUEUED, TASK_STATUS_DISPATCHED, TASK_STATUS_RECEIVED, TASK_STATUS_STARTED, TASK_STATUS_VERIFYING, TASK_STATUS_UPGRADING}
