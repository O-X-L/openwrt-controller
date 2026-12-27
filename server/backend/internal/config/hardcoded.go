package config

import "time"

const (
	HEADER_AUTHORIZATION = "Authorization"

	// HEADER_CSRF_TOKEN is the anti-CSRF header a browser session (COOKIE_SESSION) must
	// present on every mutating request - not needed for "Authorization: Bearer" calls,
	// since cookies are sent automatically cross-site (what CSRF guards against) but that header isn't.
	HEADER_CSRF_TOKEN = "X-CSRF-Token"

	// COOKIE_SESSION (HttpOnly) and COOKIE_CSRF (JS-readable) are set together by
	// POST /a/session - see types.Session's doc comment.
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

	// TASK_KIND_APK_PIN re-pins a device's apk version constraint to a new compatibility
	// line after a controller upgrade (internal/apkpin); delivered over rx/task, the agent
	// routes it to its dedicated handle_apk_pin handler.
	TASK_KIND_APK_PIN = "apk_pin"

	// TASK_KIND_PACKAGE_UPGRADE upgrades an apk package (e.g. controller-agent) as a
	// generic-style task (an "apk update && apk upgrade <pkg>" command, or the bootstrap's
	// self-restart variant for the agent itself); delivered over rx/task, handled by the
	// agent's handle_generic_task. Distinct from generic so the management-task lock can
	// identify an in-flight package upgrade without inspecting payloads.
	TASK_KIND_PACKAGE_UPGRADE = "package_upgrade"

	// TASK_KIND_SYSTEM_UPGRADE is a dedicated task type for firmware upgrades, over its own rx/upgrade topic.
	TASK_KIND_SYSTEM_UPGRADE = "system_upgrade"

	TASK_STATUS_QUEUED     = "queued"
	TASK_STATUS_DISPATCHED = "dispatched"

	// TASK_STATUS_RECEIVED is config-update-only: the agent acked receipt ("rcv") but
	// hasn't sent "start" - still running pre-update verification (e.g. the ping check).
	// Without it, a config update stuck there would look like one never delivered.
	TASK_STATUS_RECEIVED = "received"

	TASK_STATUS_STARTED   = "started"
	TASK_STATUS_VERIFYING = "verifying"

	// TASK_STATUS_UPGRADING is system-upgrade-only: the agent reported it is flashing
	// and going down. It is terminal only by observation - on reconnect the firmware
	// version is compared to the target (finished/failed), else the timeout sweep marks timed_out.
	TASK_STATUS_UPGRADING = "upgrading"

	TASK_STATUS_FINISHED  = "finished"
	TASK_STATUS_FAILED    = "failed"
	TASK_STATUS_TIMED_OUT = "timed_out"

	// TASK_STATUS_FAILED_ROLLED_BACK is config-update-only: the update failed but the
	// agent's automatic rollback succeeded, restoring the previous known-good config -
	// distinct from TASK_STATUS_FAILED (rollback failed or never attempted; see
	// controller-agent.lua's config_update_verify_rollback).
	TASK_STATUS_FAILED_ROLLED_BACK = "failed_rolled_back"

	// MaxGroupDepth counts "global" as depth 1 and "default" as depth 2, leaving 8 levels
	// for user-created groups; fixed for now (Roadmap B5), not env-tunable.
	MaxGroupDepth = 10

	// SessionIdleTimeout is how long a browser session stays valid since creation - no
	// rotation yet (unlike server/example), a fixed expiry suffices for a single admin
	// user; add rotation if/when real multi-user sessions need it.
	SessionIdleTimeout = 24 * time.Hour

	// FirmwareDownloadTokenTTL is how long an issued single-use firmware download token stays valid.
	FirmwareDownloadTokenTTL = 15 * time.Minute

	// FIRMWARE_DOWNLOAD_URL_PATH is the URL path, on the dedicated device-facing firmware
	// listener, under which devices fetch cached firmware images (the single-use token follows).
	FIRMWARE_DOWNLOAD_URL_PATH = "/fwdl/"
)

// TASK_STATUSES_IN_PROGRESS is every status a task can hold before reaching a terminal
// one - "not done yet", used by internal/cleanup's timeout sweep to find tasks stuck mid-flight.
var TASK_STATUSES_IN_PROGRESS = []string{TASK_STATUS_QUEUED, TASK_STATUS_DISPATCHED, TASK_STATUS_RECEIVED, TASK_STATUS_STARTED, TASK_STATUS_VERIFYING, TASK_STATUS_UPGRADING}
