package config

import (
	"net"
	"os"
	"strconv"
	"strings"
)

const (
	// ENV_INITIAL_ADMIN_PWD_HASH is a pre-hashed Argon2 string (scripts/hash-password.sh)
	// that seeds the "admin" user on first startup; re-applied when the stored hash is
	// empty - the CLI admin-password reset path. Plaintext never touches config/history.
	ENV_INITIAL_ADMIN_PWD_HASH = "OWC_INITIAL_ADMIN_PWD_HASH"

	// ENV_DEV_FRONTEND_ORIGIN is the extra CORS origin for `vite dev`; the embedded
	// production frontend is same-origin and never needs CORS. Dev-only - a
	// production install never sets it.
	ENV_DEV_FRONTEND_ORIGIN = "OWC_DEV_FRONTEND_ORIGIN"

	// ENV_STATS_RETENTION_HOURS is how long a raw device-stats row is kept before purging.
	ENV_STATS_RETENTION_HOURS = "OWC_STATS_RETENTION_HOURS"

	// ENV_TASK_RETENTION_HOURS is how long a *management* task's row (config updates,
	// ad-hoc commands, reboots) is kept; monitoring tasks use ENV_MONITOR_TASK_RETENTION_HOURS.
	ENV_TASK_RETENTION_HOURS = "OWC_TASK_RETENTION_HOURS"

	// ENV_MONITOR_TASK_RETENTION_HOURS is how long a *monitoring* task's row is kept -
	// much shorter: its outcome already lives in the stats table.
	ENV_MONITOR_TASK_RETENTION_HOURS = "OWC_TASK_MONITOR_RETENTION_HOURS"

	// ENV_TASK_TIMEOUT_SECONDS is how long a task may sit in an in-progress status with
	// no new event before the timeout-sweep job marks it timed out.
	ENV_TASK_TIMEOUT_SECONDS = "OWC_TASK_TIMEOUT_SEC"

	// ENV_UPGRADE_TASK_TIMEOUT_SECONDS is the same, but specifically for
	// system_upgrade tasks - a firmware flash + reboot + firstboot reinstall
	// takes far longer than a config update, so it gets its own (longer)
	// timeout.
	ENV_UPGRADE_TASK_TIMEOUT_SECONDS = "OWC_UPGRADE_TASK_TIMEOUT_SEC"

	// ENV_STATS_ROLLUP_{5M,1H,1D}_RETENTION_HOURS: how long each rollup tier is kept -
	// progressively longer, since a coarser tier is far more compact than raw stats.
	ENV_STATS_ROLLUP_5M_RETENTION_HOURS = "OWC_STATS_ROLLUP_5M_RETENTION_HOURS"
	ENV_STATS_ROLLUP_1H_RETENTION_HOURS = "OWC_STATS_ROLLUP_1H_RETENTION_HOURS"
	ENV_STATS_ROLLUP_1D_RETENTION_HOURS = "OWC_STATS_ROLLUP_1D_RETENTION_HOURS"

	// ENV_ONLINE_HEARTBEAT_TIMEOUT_SECONDS is how long an online device may go without a
	// heartbeat before being marked offline (a safety net for never-observed disconnects).
	ENV_ONLINE_HEARTBEAT_TIMEOUT_SECONDS = "OWC_ONLINE_HEARTBEAT_TIMEOUT_SEC"

	// ENV_ONLINE_HISTORY_RETENTION_HOURS is how long a closed OnlineTransition row is kept;
	// an open (ongoing) transition is never purged.
	ENV_ONLINE_HISTORY_RETENTION_HOURS = "OWC_ONLINE_HISTORY_RETENTION_HOURS"

	// ENV_MONITOR_INTERVAL_SECONDS is how often each monitoring task is dispatched - a
	// single global knob (not per-task/per-group), mostly so the e2e suite can run short.
	ENV_MONITOR_INTERVAL_SECONDS = "OWC_MONITOR_INTERVAL_SEC"

	// ENV_MONITOR_WIRELESS_INTERVAL_SECONDS is the faster interval for the wifi-clients
	// task (clients roam). Defaults to 30s.
	ENV_MONITOR_WIRELESS_INTERVAL_SECONDS = "OWC_MONITOR_WIRELESS_INTERVAL_SEC"

	// ENV_WIFI_CLIENT_MAC_HASHING stores Wi-Fi client MACs hashed (default) vs raw. Raw
	// MACs are personal data; toggling it makes rows written before/after not correlate.
	ENV_WIFI_CLIENT_MAC_HASHING = "OWC_WIFI_CLIENT_MAC_HASHING"

	// ENV_WIFI_CLIENTS_RETENTION_HOURS is how long raw per-client wifi_clients rows are kept.
	ENV_WIFI_CLIENTS_RETENTION_HOURS = "OWC_WIFI_CLIENTS_RETENTION_HOURS"

	// ENV_WIFI_STATS_RETENTION_HOURS is how long the per-SSID rollup is kept; unset falls
	// back to ENV_STATS_RETENTION_HOURS.
	ENV_WIFI_STATS_RETENTION_HOURS = "OWC_WIFI_STATS_RETENTION_HOURS"

	// ENV_MONITOR_STAGGER_MS staggers each monitoring task's dispatch by this many ms per
	// task index, so they don't all fire at once. 0 disables the stagger.
	ENV_MONITOR_STAGGER_MS = "OWC_MONITOR_STAGGER_MS"

	// ENV_DB_DRIVER selects "sqlite" (default) or "postgres" - same store code, different dialector.
	ENV_DB_DRIVER = "OWC_DB_DRIVER"

	// ENV_PATH_DATA can be used to override the default data-directory location
	ENV_PATH_DATA = "OWC_PATH_DATA"

	// ENV_SQLITE_PATH is the SQLite file, used when ENV_DB_DRIVER is "sqlite".
	ENV_SQLITE_PATH = "OWC_SQLITE_PATH"

	ENV_PSQL_HOST     = "OWC_PSQL_HOST"
	ENV_PSQL_PORT     = "OWC_PSQL_PORT"
	ENV_PSQL_USER     = "OWC_PSQL_USER"
	ENV_PSQL_PASSWORD = "OWC_PSQL_PASSWORD"
	ENV_PSQL_DB       = "OWC_PSQL_DB"
	ENV_PSQL_SSLMODE  = "OWC_PSQL_SSLMODE"

	ENV_WEB_LISTENER = "OWC_WEB_LISTENER"
	ENV_TLS_ENABLED  = "OWC_TLS_ENABLED"
	ENV_TLS_CERT     = "OWC_TLS_CERT"
	ENV_TLS_KEY      = "OWC_TLS_KEY"

	// ENV_MQTT_LISTENER is the embedded broker's device-facing mTLS listener.
	ENV_MQTT_LISTENER = "OWC_MQTT_LISTENER"

	// ENV_DEVICE_CONTROLLER_ENDPOINT/_PORT are the hostname/port a device's onboarding
	// command tells it to connect to. Unlike other settings, a set env var always wins
	// over the DB override (see ResolveEffectiveGlobalSystemSettings).
	ENV_DEVICE_CONTROLLER_ENDPOINT = "OWC_DEVICE_CONTROLLER_ENDPOINT"
	ENV_DEVICE_CONTROLLER_PORT     = "OWC_DEVICE_CONTROLLER_PORT"
	// ENV_DEVICE_ONBOARDING_PASSPHRASE encrypts every onboarding command's config blob
	// (same env-wins-over-DB resolution as above); setup.sh prompts for it on the device.
	ENV_DEVICE_ONBOARDING_PASSPHRASE = "OWC_DEVICE_ONBOARDING_PASSPHRASE"

	// ENV_DEVICE_CONTROLLER_FIRMWARE_PORT is the port devices reach the
	// controller's firmware-download endpoint on (see
	// GetDeviceControllerFirmwarePort). Defaults to the dedicated firmware
	// listener's own port (OWC_FIRMWARE_LISTENER).
	ENV_DEVICE_CONTROLLER_FIRMWARE_PORT = "OWC_DEVICE_CONTROLLER_FIRMWARE_PORT"

	// ENV_FIRMWARE_LISTENER is the address of the dedicated, device-facing HTTPS
	// listener that serves cached firmware images (the tokenized download). It is
	// minimal on purpose: devices never touch the admin API/WebUI.
	ENV_FIRMWARE_LISTENER = "OWC_FIRMWARE_LISTENER"

	// ENV_REPO_URL is the base URL of the agent apk repo devices fetch from (setup.sh, ...).
	// When set it overrides the public mirror (ENV_REPO_MIRROR) entirely - this is the
	// knob for a custom/local apk-repository (docs/source/usage/local_apk_repo.rst).
	ENV_REPO_URL = "OWC_REPO_URL"

	// ENV_REPO_MIRROR selects which public apk-repository mirror to use when
	// ENV_REPO_URL is not set: "github" (default) or "codeberg", or "oxl.app".
	ENV_REPO_MIRROR = "OWC_REPO_MIRROR"

	// ENV_REPO_SIGNING_PUBKEY is the base64 apk repo-signing public key to trust,
	// overriding the hardcoded public-repository default. Only needed for a custom
	// repository that re-signs its own packages (a plain mirror keeps the project key).
	ENV_REPO_SIGNING_PUBKEY = "OWC_REPO_SIGNING_PUBKEY"

	// ENV_REPO_CA_FILE is the public cert/CA the repo is served with when it isn't the
	// controller's root CA; the onboarding command embeds it as the repo's trust anchor.
	ENV_REPO_CA_FILE = "OWC_REPO_CA_FILE"

	// ENV_REPO_LISTENER is the address of the controller's own HTTPS listener that serves
	// the agent apk repo's static files (Roadmap A10), reusing the same server cert as the API.
	ENV_REPO_LISTENER = "OWC_REPO_LISTENER"

	// ENV_PATH_APKREPO is the directory ENV_REPO_LISTENER serves (the built package + repo index).
	ENV_PATH_APKREPO = "OWC_PATH_APKREPO"

	// ENV_OPENWRT_VERSIONS_URL overrides the OpenWrt release index internal/firmware fetches.
	ENV_OPENWRT_VERSIONS_URL = "OWC_OPENWRT_VERSIONS_URL"

	// ENV_PKI_AUTO_INIT lets the controller create its own PKI on start when the files
	// don't exist (never replaces what exists). The container image turns it on.
	ENV_PKI_AUTO_INIT = "OWC_PKI_AUTO_INIT"

	// ENV_TLS_EXTRA_HOSTNAMES: extra DNS names/IPs (comma separated) the auto-created
	// server certificate must be valid for.
	ENV_TLS_EXTRA_HOSTNAMES = "OWC_TLS_EXTRA_HOSTNAMES"

	ENV_CA_CERT_PATH = "OWC_CA_CERT_PATH"
	ENV_CA_KEY_PATH  = "OWC_CA_KEY_PATH"

	// ENV_ROOT_CA_CERT is the one root CA every service verifies a TLS server cert against.
	ENV_ROOT_CA_CERT = "OWC_ROOT_CA_CERT"

	// ENV_CONTAINERIZED tells the service if it is running inside a container
	ENV_CONTAINERIZED = "OWC_CONTAINERIZED"
)

func GetInitialAdminPasswordHash() string {
	return os.Getenv(ENV_INITIAL_ADMIN_PWD_HASH)
}

func GetDevFrontendOrigin() string {
	return os.Getenv(ENV_DEV_FRONTEND_ORIGIN)
}

// GetStatsRetentionHours defaults to 30 days.
func GetStatsRetentionHours() int {
	const defaultHours = 30 * 24
	hours, err := strconv.Atoi(getEnvOrDefault(ENV_STATS_RETENTION_HOURS, strconv.Itoa(defaultHours)))
	if err != nil || hours <= 0 {
		return defaultHours
	}
	return hours
}

// GetTaskRetentionHours defaults to 7 days - management rows are kept for
// "what was applied when" troubleshooting.
func GetTaskRetentionHours() int {
	const defaultHours = 7 * 24
	hours, err := strconv.Atoi(getEnvOrDefault(ENV_TASK_RETENTION_HOURS, strconv.Itoa(defaultHours)))
	if err != nil || hours <= 0 {
		return defaultHours
	}
	return hours
}

// GetMonitorTaskRetentionHours defaults to 2h - monitoring rows are high-volume
// and their outcome already lives in the stats table.
func GetMonitorTaskRetentionHours() int {
	const defaultHours = 2
	hours, err := strconv.Atoi(getEnvOrDefault(ENV_MONITOR_TASK_RETENTION_HOURS, strconv.Itoa(defaultHours)))
	if err != nil || hours <= 0 {
		return defaultHours
	}
	return hours
}

// GetTaskTimeoutSeconds defaults to 10min - enough for a config-update's
// apply+verify plus a rollback+reapply.
func GetTaskTimeoutSeconds() int {
	const defaultSeconds = 600
	seconds, err := strconv.Atoi(getEnvOrDefault(ENV_TASK_TIMEOUT_SECONDS, strconv.Itoa(defaultSeconds)))
	if err != nil || seconds <= 0 {
		return defaultSeconds
	}
	return seconds
}

// GetUpgradeTaskTimeoutSeconds defaults to 20min - a firmware upgrade's
// flash + reboot + firstboot reinstall legitimately takes that long on
// slow devices, where a 10-minute window would mark the task timed_out
// before the device has finished reinstalling the agent.
func GetUpgradeTaskTimeoutSeconds() int {
	const defaultSeconds = 1200
	seconds, err := strconv.Atoi(getEnvOrDefault(ENV_UPGRADE_TASK_TIMEOUT_SECONDS, strconv.Itoa(defaultSeconds)))
	if err != nil || seconds <= 0 {
		return defaultSeconds
	}
	return seconds
}

// GetStatsRollup5MRetentionHours defaults to 60 days - a bit longer than raw
// stats, so rolled-up 5m history outlives raw rows.
func GetStatsRollup5MRetentionHours() int {
	const defaultHours = 60 * 24
	hours, err := strconv.Atoi(getEnvOrDefault(ENV_STATS_ROLLUP_5M_RETENTION_HOURS, strconv.Itoa(defaultHours)))
	if err != nil || hours <= 0 {
		return defaultHours
	}
	return hours
}

// GetStatsRollup1HRetentionHours defaults to ~1/2 year - hourly rows are compact
// enough to keep far longer than raw data.
func GetStatsRollup1HRetentionHours() int {
	const defaultHours = 180 * 24
	hours, err := strconv.Atoi(getEnvOrDefault(ENV_STATS_ROLLUP_1H_RETENTION_HOURS, strconv.Itoa(defaultHours)))
	if err != nil || hours <= 0 {
		return defaultHours
	}
	return hours
}

// GetStatsRollup1DRetentionHours defaults to ~2 years - the daily tier is tiny,
// little reason to purge it aggressively.
func GetStatsRollup1DRetentionHours() int {
	const defaultHours = 2 * 365 * 24
	hours, err := strconv.Atoi(getEnvOrDefault(ENV_STATS_ROLLUP_1D_RETENTION_HOURS, strconv.Itoa(defaultHours)))
	if err != nil || hours <= 0 {
		return defaultHours
	}
	return hours
}

// GetOnlineHeartbeatTimeoutSeconds defaults to 120s - clears a 60s keepalive's
// worst case with margin for reconnect latency.
func GetOnlineHeartbeatTimeoutSeconds() int {
	const defaultSeconds = 120
	seconds, err := strconv.Atoi(getEnvOrDefault(ENV_ONLINE_HEARTBEAT_TIMEOUT_SECONDS, strconv.Itoa(defaultSeconds)))
	if err != nil || seconds <= 0 {
		return defaultSeconds
	}
	return seconds
}

// GetOnlineHistoryRetentionHours defaults to 60 days, matching GetStatsRetentionHours.
func GetOnlineHistoryRetentionHours() int {
	const defaultHours = 60 * 24
	hours, err := strconv.Atoi(getEnvOrDefault(ENV_ONLINE_HISTORY_RETENTION_HOURS, strconv.Itoa(defaultHours)))
	if err != nil || hours <= 0 {
		return defaultHours
	}
	return hours
}

// GetMonitorIntervalSeconds defaults to 60s.
func GetMonitorIntervalSeconds() int {
	const defaultSeconds = 60
	seconds, err := strconv.Atoi(getEnvOrDefault(ENV_MONITOR_INTERVAL_SECONDS, strconv.Itoa(defaultSeconds)))
	if err != nil || seconds <= 0 {
		return defaultSeconds
	}
	return seconds
}

// GetMonitorWirelessIntervalSeconds defaults to 30s - the faster wifi-clients sample rate.
func GetMonitorWirelessIntervalSeconds() int {
	const defaultSeconds = 30
	seconds, err := strconv.Atoi(getEnvOrDefault(ENV_MONITOR_WIRELESS_INTERVAL_SECONDS, strconv.Itoa(defaultSeconds)))
	if err != nil || seconds <= 0 {
		return defaultSeconds
	}
	return seconds
}

// GetWifiClientMACHashing defaults to true (hashed); "0"/"false" stores the raw address.
func GetWifiClientMACHashing() bool {
	v := strings.ToLower(getEnvOrDefault(ENV_WIFI_CLIENT_MAC_HASHING, "1"))
	return v != "0" && v != "false"
}

// GetWifiClientsRetentionHours defaults to 48h for the high-volume raw wifi_clients table.
func GetWifiClientsRetentionHours() int {
	const defaultHours = 48
	hours, err := strconv.Atoi(getEnvOrDefault(ENV_WIFI_CLIENTS_RETENTION_HOURS, strconv.Itoa(defaultHours)))
	if err != nil || hours <= 0 {
		return defaultHours
	}
	return hours
}

// GetWifiStatsRetentionHours returns the per-SSID rollup retention: the
// dedicated ENV_WIFI_STATS_RETENTION_HOURS when set to a usable value,
// otherwise GetStatsRetentionHours (the default-stats retention it falls back
// to).
func GetWifiStatsRetentionHours() int {
	if v := os.Getenv(ENV_WIFI_STATS_RETENTION_HOURS); v != "" {
		if hours, err := strconv.Atoi(v); err == nil && hours > 0 {
			return hours
		}
	}
	return GetStatsRetentionHours()
}

// GetMonitorStaggerMs defaults to 500ms; 0 disables the stagger.
func GetMonitorStaggerMs() int {
	const defaultMs = 500
	ms, err := strconv.Atoi(getEnvOrDefault(ENV_MONITOR_STAGGER_MS, strconv.Itoa(defaultMs)))
	if err != nil || ms < 0 {
		return defaultMs
	}
	return ms
}

// GetDBDriver returns "sqlite" (default) or "postgres".
func GetDBDriver() string {
	return getEnvOrDefault(ENV_DB_DRIVER, "sqlite")
}

func IsContainerized() bool {
	val := os.Getenv(ENV_CONTAINERIZED)
	return val != "" && val != "0" && val != "false"
}

func GetDataRoot() string {
	customDataRoot := strings.TrimRight(os.Getenv(ENV_PATH_DATA), "/")
	if customDataRoot != "" {
		return customDataRoot
	}
	if IsContainerized() {
		return "/data"
	}
	return "/var/local/openwrt-controller"
}

func GetSQLitePath() string {
	return getEnvOrDefault(ENV_SQLITE_PATH, GetDataRoot()+"/controller_sqlite.db")
}

// GetFirmwareDir is where cached firmware images are stored (a subdirectory of
// the data root). Each image's file lives under this directory; the DB row
// holds the path + trusted sha256.
func GetFirmwareDir() string {
	return GetDataRoot() + "/firmware"
}

func GetWebListener() string {
	return getEnvOrDefault(ENV_WEB_LISTENER, "127.0.0.1:8443")
}

func GetTLSCert() string {
	return getEnvOrDefault(ENV_TLS_CERT, GetDataRoot()+"/pki/api.crt")
}

func GetTLSEnabled() bool {
	tlsEnabled := strings.ToLower(getEnvOrDefault(ENV_TLS_ENABLED, "1"))
	return tlsEnabled == "1" || tlsEnabled == "true"
}

func GetTLSKey() string {
	return getEnvOrDefault(ENV_TLS_KEY, GetDataRoot()+"/pki/api.key")
}

// GetMQTTListener is the address the embedded broker's device-facing
// TLS listener binds to.
func GetMQTTListener() string {
	return getEnvOrDefault(ENV_MQTT_LISTENER, "0.0.0.0:8883")
}

// GetRootCACert returns OWC_ROOT_CA_CERT when set, empty otherwise. Empty means
// "use the system trust store" for Postgres and "fetch setup.sh without
// --cacert" for the onboarding command.
func GetRootCACert() string {
	return os.Getenv(ENV_ROOT_CA_CERT)
}

// GetPKIRootCACert is the path of the controller's own root CA (created by the
// PKI, handed to devices as their TLS trust anchor). Defaults to
// <data-root>/pki/ca.crt; OWC_ROOT_CA_CERT overrides it (e.g. an external PKI).
func GetPKIRootCACert() string {
	return getEnvOrDefault(ENV_ROOT_CA_CERT, GetDataRoot()+"/pki/ca.crt")
}

func GetDeviceControllerEndpoint() string {
	return getEnvOrDefault(ENV_DEVICE_CONTROLLER_ENDPOINT, "openwrt.internal")
}

// GetDeviceControllerPort defaults to the MQTT listener's port (8883) and
// falls back to that same default when OWC_DEVICE_CONTROLLER_PORT is unparsable.
func GetDeviceControllerPort() int {
	defaultPort := 8883
	if _, p, err := net.SplitHostPort(GetMQTTListener()); err == nil {
		if n, err := strconv.Atoi(p); err == nil {
			defaultPort = n
		}
	}
	port := getEnvOrDefault(ENV_DEVICE_CONTROLLER_PORT, strconv.Itoa(defaultPort))
	n, err := strconv.Atoi(port)
	if err != nil {
		return defaultPort
	}
	return n
}

func GetDeviceOnboardingPassphrase() string {
	return os.Getenv(ENV_DEVICE_ONBOARDING_PASSPHRASE)
}

// GetFirmwareListener returns the address of the dedicated, device-facing HTTPS
// listener that serves cached firmware images. Distinct from the admin API/WebUI
// listener on purpose - devices never reach the web app. Defaults to 0.0.0.0:8445.
func GetFirmwareListener() string {
	return getEnvOrDefault(ENV_FIRMWARE_LISTENER, "0.0.0.0:8445")
}

// GetFirmwarePort returns the dedicated device-facing firmware-download
// listener's port, parsed from OWC_FIRMWARE_LISTENER (default 8445).
func GetFirmwarePort() int {
	const defaultPort = 8445
	_, p, err := net.SplitHostPort(GetFirmwareListener())
	if err != nil {
		return defaultPort
	}
	n, err := strconv.Atoi(p)
	if err != nil {
		return defaultPort
	}
	return n
}

// GetDeviceControllerFirmwarePort returns the port devices reach the
// controller's firmware-download endpoint on: OWC_DEVICE_CONTROLLER_FIRMWARE_PORT
// when set (e.g. a reverse-proxy port), else the dedicated listener's own port.
// Devices already reach the same host for MQTT (OWC_DEVICE_CONTROLLER_ENDPOINT),
// so only the port needs overriding.
func GetDeviceControllerFirmwarePort() int {
	if v := os.Getenv(ENV_DEVICE_CONTROLLER_FIRMWARE_PORT); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return GetFirmwarePort()
}

// GetDeviceFirmwareDownloadBaseURL is the controller URL devices fetch firmware
// images from: https://<device-controller-endpoint>:<device-controller-firmware-port>
// (http only when TLS is disabled, i.e. the local dev workflow). The device
// already trusts the controller's cert via the root CA it was onboarded with.
func GetDeviceFirmwareDownloadBaseURL() string {
	scheme := "https"
	if !GetTLSEnabled() {
		scheme = "http"
	}
	return scheme + "://" + GetDeviceControllerEndpoint() + ":" + strconv.Itoa(GetDeviceControllerFirmwarePort())
}

// IsDeviceControllerEndpointSetViaEnv/PortSetViaEnv/PassphraseSetViaEnv
// report whether the operator actually set the env var (distinct from the
// getter, which returns a default even when unset). ResolveEffectiveGlobalSystemSettings
// uses these to let env win over a DB override; the WebUI uses them to lock
// a field read-only once its env var governs it.
func IsDeviceControllerEndpointSetViaEnv() bool {
	v, ok := os.LookupEnv(ENV_DEVICE_CONTROLLER_ENDPOINT)
	return ok && v != ""
}

func IsDeviceControllerPortSetViaEnv() bool {
	v, ok := os.LookupEnv(ENV_DEVICE_CONTROLLER_PORT)
	return ok && v != ""
}

func IsDeviceOnboardingPassphraseSetViaEnv() bool {
	v, ok := os.LookupEnv(ENV_DEVICE_ONBOARDING_PASSPHRASE)
	return ok && v != ""
}

// DefaultRepoMirror is the public apk-repository mirror used when OWC_REPO_MIRROR
// is unset. The public repo is a plain git repo (the apk/ directory on the
// "latest" branch) served as static files - no dedicated web-server to run.
const DefaultRepoMirror = "github"

// repoMirrorNames is the set of public apk-repository mirrors the operator may
// pick from (OWC_REPO_MIRROR / the WebUI's mirror dropdown) - keep in sync with
// RepoMirrorBaseURL's switch below.
var repoMirrorNames = []string{"github", "codeberg", "oxl.app"}

// AvailableRepoMirrors returns the public apk-repository mirrors the operator
// may select, in presentation order (the WebUI renders these as its dropdown
// options so there's a single source of truth).
func AvailableRepoMirrors() []string {
	return repoMirrorNames
}

// RepoMirrorBaseURL maps a mirror name to that mirror's public apk-repository
// base URL (the directory holding packages.adb + the .apk files + setup.sh).
func RepoMirrorBaseURL(mirror string) string {
	switch strings.ToLower(strings.TrimSpace(mirror)) {
	case "codeberg":
		return "https://codeberg.org/OXL/openwrt-controller/raw/branch/latest/apk"
	case "oxl.app":
		return "https://openwrt-controller.oxl.app/apk"
	default:
		return "https://raw.githubusercontent.com/O-X-L/openwrt-controller/refs/heads/latest/apk"
	}
}

// GetRepoMirror returns the public-repository mirror (ENV_REPO_MIRROR, default
// github). Only consulted when GetRepoURL falls back to the public mirror.
func GetRepoMirror() string {
	return getEnvOrDefault(ENV_REPO_MIRROR, DefaultRepoMirror)
}

// GetRepoURL returns the base URL of the agent apk repo devices fetch from:
// OWC_REPO_URL when the operator runs a custom/local repository, else the
// public mirror selected by OWC_REPO_MIRROR.
func GetRepoURL() string {
	if v := os.Getenv(ENV_REPO_URL); v != "" {
		return v
	}
	return RepoMirrorBaseURL(GetRepoMirror())
}

// DefaultRepoSigningPubkeyB64 is the public repository's apk repo-signing
// public key (base64 PEM) - the fallback for GetRepoSigningPubkeyB64. It must
// match the key the public repo's packages.adb/.apk files are signed with.
// The published copy lives at apk/signing.crt in the repo.
const DefaultRepoSigningPubkeyB64 = "LS0tLS1CRUdJTiBQVUJMSUMgS0VZLS0tLS0KTUhZd0VBWUhLb1pJemowQ0FRWUZLNEVFQUNJRFlnQUVjdnVrUE5MWDVJSVdQeUtNMWJob255ampJVEJHdzU3VwpzYVAralhIc3FieW5EK20zUnFrK01CU01lVTI2WGVQaXF3dm1mM1cwMlJraXhoMzduc0VFYktDS0RmcjJiN2swCityQUZRWnIxSkpYc0N1R09yZWdYWXJvTEpzeWxWWlVHCi0tLS0tRU5EIFBVQkxJQyBLRVktLS0tLQo="

// GetRepoSigningPubkeyB64 returns the base64 apk repo-signing public key the
// onboarding command embeds so a device trusts the repo: OWC_REPO_SIGNING_PUBKEY
// when set (a custom repo that re-signs), else the public-repository default.
func GetRepoSigningPubkeyB64() string {
	return getEnvOrDefault(ENV_REPO_SIGNING_PUBKEY, DefaultRepoSigningPubkeyB64)
}

// GetSetupScriptURL is where a device downloads the onboarding script from -
// always <repo-url>/setup.sh.
func GetSetupScriptURL() string {
	return strings.TrimSuffix(GetRepoURL(), "/") + "/setup.sh"
}

// IsRepoURLSetViaEnv reports whether the operator explicitly set OWC_REPO_URL
// (runs a custom/local apk-repository rather than the public mirror).
func IsRepoURLSetViaEnv() bool {
	v, ok := os.LookupEnv(ENV_REPO_URL)
	return ok && v != ""
}

// IsRepoMirrorSetViaEnv reports whether the operator explicitly set
// OWC_REPO_MIRROR (distinct from GetRepoMirror's "github" default).
func IsRepoMirrorSetViaEnv() bool {
	v, ok := os.LookupEnv(ENV_REPO_MIRROR)
	return ok && v != ""
}

// IsRepoSigningPubkeySetViaEnv reports whether the operator explicitly set
// OWC_REPO_SIGNING_PUBKEY (distinct from the public-repository default).
func IsRepoSigningPubkeySetViaEnv() bool {
	v, ok := os.LookupEnv(ENV_REPO_SIGNING_PUBKEY)
	return ok && v != ""
}

// IsRepoCAFileSetViaEnv reports whether the operator explicitly set
// OWC_REPO_CA_FILE.
func IsRepoCAFileSetViaEnv() bool {
	v, ok := os.LookupEnv(ENV_REPO_CA_FILE)
	return ok && v != ""
}

// GetRepoCertFile returns the path OWC_REPO_CA_FILE points at; empty = use the root CA.
func GetRepoCertFile() string {
	return os.Getenv(ENV_REPO_CA_FILE)
}

// GetRepoListener defaults to 0.0.0.0:8444 - a distinct port from the WebUI so
// the repo can be exposed to devices independently.
func GetRepoListener() string {
	return getEnvOrDefault(ENV_REPO_LISTENER, "0.0.0.0:8444")
}

// GetRepoDir defaults to /var/www/openwrt_controller_repo/ (where build_agent_repo.sh publishes).
func GetRepoDir() string {
	return getEnvOrDefault(ENV_PATH_APKREPO, "/var/www/openwrt_controller_repo/")
}

// DefaultOpenWrtVersionsURL is the official OpenWrt release index
// (internal/firmware fetches it to learn the latest stable release).
const DefaultOpenWrtVersionsURL = "https://downloads.openwrt.org/.versions.json"

// GetOpenWrtVersionsURL returns the release index internal/firmware fetches (override when set).
func GetOpenWrtVersionsURL() string {
	return getEnvOrDefault(ENV_OPENWRT_VERSIONS_URL, DefaultOpenWrtVersionsURL)
}

func GetPKIAutoInit() bool {
	v := strings.ToLower(os.Getenv(ENV_PKI_AUTO_INIT))
	return v != "0" && v != "false"
}

func GetTLSExtraHostnames() []string {
	var out []string
	for _, h := range strings.Split(os.Getenv(ENV_TLS_EXTRA_HOSTNAMES), ",") {
		if h = strings.TrimSpace(h); h != "" {
			out = append(out, h)
		}
	}
	return out
}

func GetCACertPath() string {
	return getEnvOrDefault(ENV_CA_CERT_PATH, GetDataRoot()+"/pki/subca.crt")
}

func GetCAKeyPath() string {
	return getEnvOrDefault(ENV_CA_KEY_PATH, GetDataRoot()+"/pki/subca.key")
}

func GetPSQLConnection() string {
	host := getEnvOrDefault(ENV_PSQL_HOST, "localhost")
	port := getEnvOrDefault(ENV_PSQL_PORT, "5432")
	user := getEnvOrDefault(ENV_PSQL_USER, "openwrt-controller")
	password := getEnvOrDefault(ENV_PSQL_PASSWORD, "")
	dbName := getEnvOrDefault(ENV_PSQL_DB, "openwrt-controller")
	sslMode := getEnvOrDefault(ENV_PSQL_SSLMODE, "disable")

	conn := "host=" + host + " port=" + port + " user=" + user +
		" password=" + password + " dbname=" + dbName + " sslmode=" + sslMode
	// Only add sslrootcert when the operator explicitly set OWC_ROOT_CA_CERT:
	// the controller's own PKI root CA (GetPKIRootCACert) is not the CA that
	// signs a Postgres server cert, so it must not be used by default.
	if rootCert, ok := os.LookupEnv(ENV_ROOT_CA_CERT); ok && rootCert != "" {
		conn += " sslrootcert=" + rootCert
	}
	return conn
}

func getEnvOrDefault(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
