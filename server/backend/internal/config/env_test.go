package config

import (
	"os"
	"testing"
)

func TestGetMonitorIntervalSecondsDefault(t *testing.T) {
	os.Unsetenv(ENV_MONITOR_INTERVAL_SECONDS)
	if got := GetMonitorIntervalSeconds(); got != 60 {
		t.Errorf("expected default 60, got %d", got)
	}
}

func TestGetMonitorIntervalSecondsOverride(t *testing.T) {
	t.Setenv(ENV_MONITOR_INTERVAL_SECONDS, "5")
	if got := GetMonitorIntervalSeconds(); got != 5 {
		t.Errorf("expected overridden 5, got %d", got)
	}
}

func TestGetMonitorIntervalSecondsInvalidFallsBackToDefault(t *testing.T) {
	for _, v := range []string{"not-a-number", "0", "-5"} {
		t.Run(v, func(t *testing.T) {
			t.Setenv(ENV_MONITOR_INTERVAL_SECONDS, v)
			if got := GetMonitorIntervalSeconds(); got != 60 {
				t.Errorf("expected fallback to default 60 for %q, got %d", v, got)
			}
		})
	}
}

func TestGetMonitorWirelessIntervalSecondsDefault(t *testing.T) {
	os.Unsetenv(ENV_MONITOR_WIRELESS_INTERVAL_SECONDS)
	if got := GetMonitorWirelessIntervalSeconds(); got != 30 {
		t.Errorf("expected default 30, got %d", got)
	}
}

func TestGetMonitorWirelessIntervalSecondsOverride(t *testing.T) {
	t.Setenv(ENV_MONITOR_WIRELESS_INTERVAL_SECONDS, "5")
	if got := GetMonitorWirelessIntervalSeconds(); got != 5 {
		t.Errorf("expected overridden 5, got %d", got)
	}
}

func TestGetMonitorWirelessIntervalSecondsInvalidFallsBackToDefault(t *testing.T) {
	for _, v := range []string{"not-a-number", "0", "-5"} {
		t.Run(v, func(t *testing.T) {
			t.Setenv(ENV_MONITOR_WIRELESS_INTERVAL_SECONDS, v)
			if got := GetMonitorWirelessIntervalSeconds(); got != 30 {
				t.Errorf("expected fallback to default 30 for %q, got %d", v, got)
			}
		})
	}
}

func TestGetInstalledPackagesIntervalSecondsDefault(t *testing.T) {
	os.Unsetenv(ENV_INSTALLED_PACKAGES_INTERVAL_SECONDS)
	if got := GetInstalledPackagesIntervalSeconds(); got != 3600 {
		t.Errorf("expected default 3600, got %d", got)
	}
}

func TestGetInstalledPackagesIntervalSecondsOverride(t *testing.T) {
	t.Setenv(ENV_INSTALLED_PACKAGES_INTERVAL_SECONDS, "5")
	if got := GetInstalledPackagesIntervalSeconds(); got != 5 {
		t.Errorf("expected overridden 5, got %d", got)
	}
}

func TestGetInstalledPackagesIntervalSecondsInvalidFallsBackToDefault(t *testing.T) {
	for _, v := range []string{"not-a-number", "0", "-5"} {
		t.Run(v, func(t *testing.T) {
			t.Setenv(ENV_INSTALLED_PACKAGES_INTERVAL_SECONDS, v)
			if got := GetInstalledPackagesIntervalSeconds(); got != 3600 {
				t.Errorf("expected fallback to default 3600 for %q, got %d", v, got)
			}
		})
	}
}

func TestGetMonitorStaggerMsDefault(t *testing.T) {
	os.Unsetenv(ENV_MONITOR_STAGGER_MS)
	if got := GetMonitorStaggerMs(); got != 500 {
		t.Errorf("expected default 500, got %d", got)
	}
}

func TestGetMonitorStaggerMsOverride(t *testing.T) {
	t.Setenv(ENV_MONITOR_STAGGER_MS, "250")
	if got := GetMonitorStaggerMs(); got != 250 {
		t.Errorf("expected overridden 250, got %d", got)
	}
}

func TestGetMonitorStaggerMsZeroDisablesAndInvalidFallsBack(t *testing.T) {
	t.Setenv(ENV_MONITOR_STAGGER_MS, "0")
	if got := GetMonitorStaggerMs(); got != 0 {
		t.Errorf("0 is valid and disables the stagger, got %d", got)
	}
	for _, v := range []string{"not-a-number", "-5"} {
		t.Run(v, func(t *testing.T) {
			t.Setenv(ENV_MONITOR_STAGGER_MS, v)
			if got := GetMonitorStaggerMs(); got != 500 {
				t.Errorf("expected fallback to default 500 for %q, got %d", v, got)
			}
		})
	}
}

func TestGetTaskRetentionHoursDefault(t *testing.T) {
	os.Unsetenv(ENV_TASK_RETENTION_HOURS)
	if got := GetTaskRetentionHours(); got != 7*24 {
		t.Errorf("expected default %d, got %d", 7*24, got)
	}
}

func TestGetTaskRetentionHoursOverride(t *testing.T) {
	t.Setenv(ENV_TASK_RETENTION_HOURS, "48")
	if got := GetTaskRetentionHours(); got != 48 {
		t.Errorf("expected overridden 48, got %d", got)
	}
}

func TestGetTaskRetentionHoursInvalidFallsBackToDefault(t *testing.T) {
	for _, v := range []string{"not-a-number", "0", "-5"} {
		t.Run(v, func(t *testing.T) {
			t.Setenv(ENV_TASK_RETENTION_HOURS, v)
			if got := GetTaskRetentionHours(); got != 7*24 {
				t.Errorf("expected fallback to default %d for %q, got %d", 7*24, v, got)
			}
		})
	}
}

func TestGetMonitorTaskRetentionHoursDefault(t *testing.T) {
	os.Unsetenv(ENV_MONITOR_TASK_RETENTION_HOURS)
	if got := GetMonitorTaskRetentionHours(); got != 2 {
		t.Errorf("expected default 2, got %d", got)
	}
}

func TestGetMonitorTaskRetentionHoursOverride(t *testing.T) {
	t.Setenv(ENV_MONITOR_TASK_RETENTION_HOURS, "6")
	if got := GetMonitorTaskRetentionHours(); got != 6 {
		t.Errorf("expected overridden 6, got %d", got)
	}
}

func TestGetMonitorTaskRetentionHoursInvalidFallsBackToDefault(t *testing.T) {
	for _, v := range []string{"not-a-number", "0", "-5"} {
		t.Run(v, func(t *testing.T) {
			t.Setenv(ENV_MONITOR_TASK_RETENTION_HOURS, v)
			if got := GetMonitorTaskRetentionHours(); got != 2 {
				t.Errorf("expected fallback to default 2 for %q, got %d", v, got)
			}
		})
	}
}

func TestGetOnlineHeartbeatTimeoutSecondsDefault(t *testing.T) {
	os.Unsetenv(ENV_ONLINE_HEARTBEAT_TIMEOUT_SECONDS)
	if got := GetOnlineHeartbeatTimeoutSeconds(); got != 120 {
		t.Errorf("expected default 120, got %d", got)
	}
}

func TestGetOnlineHeartbeatTimeoutSecondsOverride(t *testing.T) {
	t.Setenv(ENV_ONLINE_HEARTBEAT_TIMEOUT_SECONDS, "30")
	if got := GetOnlineHeartbeatTimeoutSeconds(); got != 30 {
		t.Errorf("expected overridden 30, got %d", got)
	}
}

func TestGetOnlineHeartbeatTimeoutSecondsInvalidFallsBackToDefault(t *testing.T) {
	for _, v := range []string{"not-a-number", "0", "-5"} {
		t.Run(v, func(t *testing.T) {
			t.Setenv(ENV_ONLINE_HEARTBEAT_TIMEOUT_SECONDS, v)
			if got := GetOnlineHeartbeatTimeoutSeconds(); got != 120 {
				t.Errorf("expected fallback to default 120 for %q, got %d", v, got)
			}
		})
	}
}

func TestGetOnlineHistoryRetentionHoursDefault(t *testing.T) {
	os.Unsetenv(ENV_ONLINE_HISTORY_RETENTION_HOURS)
	if got := GetOnlineHistoryRetentionHours(); got != 60*24 {
		t.Errorf("expected default %d, got %d", 60*24, got)
	}
}

func TestGetOnlineHistoryRetentionHoursOverride(t *testing.T) {
	t.Setenv(ENV_ONLINE_HISTORY_RETENTION_HOURS, "48")
	if got := GetOnlineHistoryRetentionHours(); got != 48 {
		t.Errorf("expected overridden 48, got %d", got)
	}
}

func TestGetOnlineHistoryRetentionHoursInvalidFallsBackToDefault(t *testing.T) {
	for _, v := range []string{"not-a-number", "0", "-5"} {
		t.Run(v, func(t *testing.T) {
			t.Setenv(ENV_ONLINE_HISTORY_RETENTION_HOURS, v)
			if got := GetOnlineHistoryRetentionHours(); got != 60*24 {
				t.Errorf("expected fallback to default %d for %q, got %d", 60*24, v, got)
			}
		})
	}
}

// TestGetRepoListenerAndDirDefaults checks the repo listener/dir defaults and their env overrides.
func TestGetRepoListenerAndDirDefaults(t *testing.T) {
	os.Unsetenv(ENV_REPO_LISTENER)
	os.Unsetenv(ENV_PATH_APKREPO)
	if got := GetRepoListener(); got != "0.0.0.0:8444" {
		t.Errorf("expected default repo listener 0.0.0.0:8444, got %q", got)
	}
	if got := GetRepoDir(); got != "/var/www/openwrt_controller_repo/" {
		t.Errorf("expected default repo dir, got %q", got)
	}

	t.Setenv(ENV_REPO_LISTENER, "127.0.0.1:9999")
	t.Setenv(ENV_PATH_APKREPO, "/srv/repo/")
	if got := GetRepoListener(); got != "127.0.0.1:9999" {
		t.Errorf("expected overridden repo listener, got %q", got)
	}
	if got := GetRepoDir(); got != "/srv/repo/" {
		t.Errorf("expected overridden repo dir, got %q", got)
	}
}

// TestIsDeviceControllerEndpointSetViaEnv guards the distinction that function exists
// for: GetDeviceControllerEndpoint has no default (returns "" when unset), so callers
// needing "did the operator actually configure this" must use IsDeviceControllerEndpointSetViaEnv.
func TestIsDeviceControllerEndpointSetViaEnv(t *testing.T) {
	os.Unsetenv(ENV_DEVICE_CONTROLLER_ENDPOINT)
	if IsDeviceControllerEndpointSetViaEnv() {
		t.Error("expected false when unset")
	}
	if GetDeviceControllerEndpoint() != "" {
		t.Errorf("expected an empty endpoint when unset (no default), got %q", GetDeviceControllerEndpoint())
	}

	t.Setenv(ENV_DEVICE_CONTROLLER_ENDPOINT, "controller.example.org")
	if !IsDeviceControllerEndpointSetViaEnv() {
		t.Error("expected true once the env var is set")
	}

	t.Setenv(ENV_DEVICE_CONTROLLER_ENDPOINT, "")
	if IsDeviceControllerEndpointSetViaEnv() {
		t.Error("expected false for an explicitly empty env var - not a usable value")
	}
}

func TestIsDeviceControllerPortSetViaEnv(t *testing.T) {
	os.Unsetenv(ENV_DEVICE_CONTROLLER_PORT)
	if IsDeviceControllerPortSetViaEnv() {
		t.Error("expected false when unset, even though GetDeviceControllerPort falls back to a default")
	}

	t.Setenv(ENV_DEVICE_CONTROLLER_PORT, "8883")
	if !IsDeviceControllerPortSetViaEnv() {
		t.Error("expected true once the env var is set")
	}
}

func TestIsDeviceOnboardingPassphraseSetViaEnv(t *testing.T) {
	os.Unsetenv(ENV_DEVICE_ONBOARDING_PASSPHRASE)
	if IsDeviceOnboardingPassphraseSetViaEnv() {
		t.Error("expected false when unset")
	}

	t.Setenv(ENV_DEVICE_ONBOARDING_PASSPHRASE, "secret")
	if !IsDeviceOnboardingPassphraseSetViaEnv() {
		t.Error("expected true once the env var is set")
	}

	t.Setenv(ENV_DEVICE_ONBOARDING_PASSPHRASE, "")
	if IsDeviceOnboardingPassphraseSetViaEnv() {
		t.Error("expected false for an explicitly empty env var - not a usable value")
	}
}

func TestPKIAutoInitAndExtraHostnames(t *testing.T) {
	t.Setenv(ENV_PKI_AUTO_INIT, "")
	if !GetPKIAutoInit() {
		t.Errorf("auto-init must be on by default")
	}
	for _, v := range []string{"1", "true", "TRUE"} {
		t.Setenv(ENV_PKI_AUTO_INIT, v)
		if !GetPKIAutoInit() {
			t.Errorf("%q must switch auto-init on", v)
		}
	}
	for _, v := range []string{"0", "false"} {
		t.Setenv(ENV_PKI_AUTO_INIT, v)
		if GetPKIAutoInit() {
			t.Errorf("%q must switch auto-init off", v)
		}
	}
	t.Setenv(ENV_TLS_EXTRA_HOSTNAMES, " a.example, ,10.0.0.5 ,b.example")
	got := GetTLSExtraHostnames()
	if len(got) != 3 || got[0] != "a.example" || got[1] != "10.0.0.5" || got[2] != "b.example" {
		t.Errorf("unexpected hostnames %v", got)
	}
	t.Setenv(ENV_TLS_EXTRA_HOSTNAMES, "")
	if len(GetTLSExtraHostnames()) != 0 {
		t.Errorf("no hostnames expected")
	}
}

func TestRepoMirrorBaseURLAndAvailableMirrors(t *testing.T) {
	if got := RepoMirrorBaseURL("github"); got != "https://raw.githubusercontent.com/O-X-L/openwrt-controller/refs/heads/latest/apk" {
		t.Errorf("unexpected github mirror URL: %q", got)
	}
	if got := RepoMirrorBaseURL("codeberg"); got != "https://codeberg.org/OXL/openwrt-controller/raw/branch/latest/apk" {
		t.Errorf("unexpected codeberg mirror URL: %q", got)
	}
	if got := RepoMirrorBaseURL("oxl.app"); got != "https://openwrt-controller.oxl.app/apk" {
		t.Errorf("unexpected oxl.app mirror URL: %q", got)
	}
	if got := RepoMirrorBaseURL(""); got != RepoMirrorBaseURL("github") {
		t.Errorf("unknown/empty mirror must fall back to the github default, got %q", got)
	}
}

func TestRepoEnvSetFlags(t *testing.T) {
	os.Unsetenv(ENV_REPO_MIRROR)
	os.Unsetenv(ENV_REPO_SIGNING_PUBKEY)
	os.Unsetenv(ENV_REPO_CA_FILE)
	if IsRepoMirrorSetViaEnv() || IsRepoSigningPubkeySetViaEnv() || IsRepoCAFileSetViaEnv() {
		t.Error("expected every repo env-set flag to be false when unset")
	}

	t.Setenv(ENV_REPO_MIRROR, "codeberg")
	t.Setenv(ENV_REPO_SIGNING_PUBKEY, "c2lnbmluZy1rZXk=")
	t.Setenv(ENV_REPO_CA_FILE, "/etc/repo/ca.crt")
	if !IsRepoMirrorSetViaEnv() || !IsRepoSigningPubkeySetViaEnv() || !IsRepoCAFileSetViaEnv() {
		t.Error("expected every repo env-set flag to be true once set")
	}

	t.Setenv(ENV_REPO_MIRROR, "")
	t.Setenv(ENV_REPO_SIGNING_PUBKEY, "")
	t.Setenv(ENV_REPO_CA_FILE, "")
	if IsRepoMirrorSetViaEnv() || IsRepoSigningPubkeySetViaEnv() || IsRepoCAFileSetViaEnv() {
		t.Error("expected false for explicitly empty env vars - not usable values")
	}
}
