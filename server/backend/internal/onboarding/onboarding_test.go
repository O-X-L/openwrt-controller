package onboarding

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/pki"
	"controller/internal/types"
)

// testSystemSettingsStore returns a db.GlobalSystemSettingsStore resolving
// to fixed, valid settings - the stand-in for
// db.GlobalSystemSettingsStore.ResolveEffectiveGlobalSystemSettings every
// BuildOnboardingCommand test needs.
func testSystemSettingsStore() db.GlobalSystemSettingsStore {
	return &db.TestMockGlobalSystemSettingsStore{
		ResolveEffectiveGlobalSystemSettingsFunc: func() (types.EffectiveGlobalSystemSettings, error) {
			return types.EffectiveGlobalSystemSettings{
				DeviceOnboardingPassphrase: "test-passphrase",
				DeviceControllerEndpoint:   "test.openwrt.internal",
				DeviceControllerPort:       8883,
				// Repo fields resolve exactly like the real store does for an
				// operator who hasn't set a DB override: straight from env (or
				// the hardcoded defaults), so tests that t.Setenv(...) see
				// their values flow through.
				RepoMirror:           config.GetRepoMirror(),
				RepoURL:              config.GetRepoURL(),
				RepoCAFile:           config.GetRepoCertFile(),
				RepoSigningPubkeyB64: config.GetRepoSigningPubkeyB64(),
			}, nil
		},
	}
}

func testCA(t *testing.T) *pki.CA {
	t.Helper()
	dir := t.TempDir()
	ca, err := pki.GenerateCA(filepath.Join(dir, "ca.crt"), filepath.Join(dir, "ca.key"))
	if err != nil {
		t.Fatalf("unexpected error creating CA: %v", err)
	}
	return ca
}

func TestBuildConfigBlobRoundTrips(t *testing.T) {
	cfg := DeviceConfig{
		ConnectID:  "abc12345",
		ConnectKey: "secret-key",
		CACertPEM:  "-----BEGIN CERTIFICATE-----\nCA\n-----END CERTIFICATE-----\n",
		ClientCert: "-----BEGIN CERTIFICATE-----\nCLIENT\n-----END CERTIFICATE-----\n",
		ClientKey:  "-----BEGIN RSA PRIVATE KEY-----\nKEY\n-----END RSA PRIVATE KEY-----\n",
	}
	systemSettings := types.EffectiveGlobalSystemSettings{
		DeviceControllerEndpoint: "test.openwrt.internal",
		DeviceControllerPort:     8443,
	}

	blob := BuildConfigBlob(cfg, systemSettings)

	if !strings.Contains(blob, "server=test.openwrt.internal\n") {
		t.Errorf("missing server line in blob: %s", blob)
	}
	if !strings.Contains(blob, "server_port=8443\n") {
		t.Errorf("missing server_port line in blob: %s", blob)
	}
	if !strings.Contains(blob, "connect_id=abc12345\n") {
		t.Errorf("missing connect_id line in blob: %s", blob)
	}

	// cert fields must be embedded base64 so the blob survives a single shell arg
	caLine := findLine(t, blob, "ca_cert=")
	decoded, err := base64.StdEncoding.DecodeString(caLine)
	if err != nil {
		t.Fatalf("ca_cert value is not valid base64: %v", err)
	}
	if string(decoded) != cfg.CACertPEM {
		t.Errorf("ca_cert did not round-trip: got %q, want %q", decoded, cfg.CACertPEM)
	}
}

func findLine(t *testing.T, blob, prefix string) string {
	t.Helper()
	for _, line := range strings.Split(blob, "\n") {
		if strings.HasPrefix(line, prefix) {
			return strings.TrimPrefix(line, prefix)
		}
	}
	t.Fatalf("no line with prefix %q found in blob: %s", prefix, blob)
	return ""
}

func TestBuildOnboardingCommandUsesConfiguredRepoURL(t *testing.T) {
	t.Setenv(config.ENV_REPO_URL, "https://repo.example.org:8444")
	cmd, err := BuildOnboardingCommand(DeviceConfig{ConnectID: "id1", ConnectKey: "key1"}, testSystemSettingsStore())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(cmd, "curl -sSL 'https://repo.example.org:8444/setup.sh' -o /tmp/setup.sh") {
		t.Errorf("expected the configured repo URL: %s", cmd)
	}
	if strings.Contains(cmd, "openwrt.internal") {
		t.Errorf("the default URL must not appear when another one is configured: %s", cmd)
	}
}

func TestBuildOnboardingEmbedsRepoValuesInBlob(t *testing.T) {
	t.Setenv(config.ENV_REPO_URL, "https://repo.example.org:8444")
	t.Setenv(config.ENV_REPO_SIGNING_PUBKEY, "c2lnbmluZy1rZXk=")

	cfg := DeviceConfig{ConnectID: "id1", ConnectKey: "key1"}
	command, blob, err := BuildOnboarding(cfg, testSystemSettingsStore())
	if err != nil {
		t.Fatal(err)
	}

	// The repo URL / signing pubkey / compat line ride inside the (encrypted)
	// blob, not as plaintext in the command - so the command stays short and
	// these values are hidden in transit.
	if strings.Contains(command, "REPO_APK=") || strings.Contains(command, "REPO_PUBKEY_B64=") || strings.Contains(command, "AGENT_COMPAT=") {
		t.Errorf("command must not carry repo values as plaintext env vars: %s", command)
	}

	// They are only recoverable by decrypting the blob, which this test's
	// decryptConfigBlob stand-in does not do - so assert via BuildConfigBlob.
	blobCfg := BuildConfigBlob(cfg, types.EffectiveGlobalSystemSettings{
		DeviceControllerEndpoint: "e",
		DeviceControllerPort:     8883,
		RepoURL:                  config.GetRepoURL(),
		RepoSigningPubkeyB64:     config.GetRepoSigningPubkeyB64(),
	})
	for _, want := range []string{
		"repo_url=https://repo.example.org:8444\n",
		"repo_pubkey_b64=c2lnbmluZy1rZXk=\n",
		"agent_compat=",
	} {
		if !strings.Contains(blobCfg, want) {
			t.Errorf("blob must contain %q: %s", want, blobCfg)
		}
	}
	// The encrypted blob itself must not leak them in plaintext.
	if strings.Contains(blob, "https://repo.example.org:8444") || strings.Contains(blob, "c2lnbmluZy1rZXk=") {
		t.Errorf("encrypted blob must not contain the repo values in plaintext: %s", blob)
	}
}

func TestBuildOnboardingChunksBlobAcrossLines(t *testing.T) {
	cfg := DeviceConfig{ConnectID: "id1", ConnectKey: "key1"}
	command, blob, err := BuildOnboarding(cfg, testSystemSettingsStore())
	if err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(command, "\n")
	if len(lines) < 3 {
		t.Fatalf("expected a multi-line command (install + fetch + chunks + cat), got %d lines: %s", len(lines), command)
	}

	// Line 1 refreshes the feed index and installs curl; the fetch line
	// downloads the setup script; the last line pipes the blob into it.
	if lines[0] != "apk update && apk add curl" {
		t.Errorf("first line must refresh the index and install curl: %q", lines[0])
	}
	if lines[1] != "curl -sSL '"+config.GetSetupScriptURL()+"' -o /tmp/setup.sh" {
		t.Errorf("second line must fetch %s: %q", config.GetSetupScriptURL(), lines[1])
	}
	if !strings.Contains(lines[len(lines)-1], " sh /tmp/setup.sh") {
		t.Errorf("last line must pipe the blob into the fetched setup script: %s", lines[len(lines)-1])
	}

	// The blob-writing lines reassemble to the exact blob, and none of them is
	// long enough to be truncated on copy-paste.
	var reassembled strings.Builder
	for _, line := range lines[2 : len(lines)-1] {
		if !strings.HasPrefix(line, "printf '%s' '") {
			t.Fatalf("unexpected blob-chunk line: %s", line)
		}
		rest := strings.TrimPrefix(line, "printf '%s' '")
		idx := strings.IndexByte(rest, '\'')
		if idx < 0 {
			t.Fatalf("malformed blob-chunk line: %s", line)
		}
		chunk := rest[:idx]
		if len(chunk) > onboardingBlobChunkSize {
			t.Errorf("blob chunk longer than onboardingBlobChunkSize (%d): %d", onboardingBlobChunkSize, len(chunk))
		}
		reassembled.WriteString(chunk)
	}
	if reassembled.String() != blob {
		t.Errorf("chunked blob does not reassemble to the original blob")
	}
}

func TestBuildOnboardingInstallsRootCA(t *testing.T) {
	dir := t.TempDir()
	rootCA := "-----BEGIN CERTIFICATE-----\nROOTCA\n-----END CERTIFICATE-----\n"
	t.Setenv(config.ENV_ROOT_CA_CERT, filepath.Join(dir, "ca.crt"))
	if err := os.WriteFile(config.GetRootCACert(), []byte(rootCA), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg := DeviceConfig{ConnectID: "id1", ConnectKey: "key1"}
	cmd, err := BuildOnboardingCommand(cfg, testSystemSettingsStore())
	if err != nil {
		t.Fatal(err)
	}

	// The repo trust anchor (root CA) is appended to the device's CA bundle so
	// curl and apk trust it via their default trust store.
	if !strings.Contains(cmd, "mkdir -p /etc/ssl/certs") {
		t.Errorf("command must create the CA-bundle dir: %s", cmd)
	}
	if !strings.Contains(cmd, "mkdir -p /etc/ssl/certs /etc/controller-agent/certs") {
		t.Errorf("command must create both cert dirs (CA bundle + agent cert dir): %s", cmd)
	}
	if !strings.Contains(cmd, "chmod 700 /etc/controller-agent/certs") {
		t.Errorf("command must lock the agent cert dir down (700) so an unprivileged user cannot list or replace its files: %s", cmd)
	}
	if !strings.Contains(cmd, "printf '%s\\n' 'ROOTCA' >> /etc/ssl/certs/ca-certificates.crt") {
		t.Errorf("command must append the auto-generated root CA to the CA bundle: %s", cmd)
	}
	if !strings.Contains(cmd, "printf '%s\\n' 'ROOTCA' >> /etc/controller-agent/certs/repo.ca.crt") {
		t.Errorf("command must persist the root CA to repo.ca.crt for the firstboot reinstall: %s", cmd)
	}
	if !strings.Contains(cmd, "chmod 600 /etc/controller-agent/certs/repo.ca.crt") {
		t.Errorf("command must lock repo.ca.crt down (600) so an unprivileged user cannot replace the trust anchor: %s", cmd)
	}
	if !strings.Contains(cmd, "curl -sSL '"+config.GetSetupScriptURL()+"' -o /tmp/setup.sh") {
		t.Errorf("command must fetch setup.sh with plain curl (CA bundle already trusted): %s", cmd)
	}

	// The CA append must precede the setup.sh fetch (otherwise curl fails).
	caIdx := strings.Index(cmd, "/etc/ssl/certs/ca-certificates.crt")
	fetchIdx := strings.Index(cmd, "curl -sSL")
	if caIdx < 0 || fetchIdx < 0 || caIdx > fetchIdx {
		t.Errorf("the root CA must be installed before curl fetches the setup script: %s", cmd)
	}
}

func TestBuildOnboardingUsesRepoCertFile(t *testing.T) {
	dir := t.TempDir()

	rootCAPath := filepath.Join(dir, "ca.crt")
	if err := os.WriteFile(rootCAPath, []byte("-----BEGIN CERTIFICATE-----\nROOTCA\n-----END CERTIFICATE-----\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.ENV_ROOT_CA_CERT, rootCAPath)

	customCertPath := filepath.Join(dir, "repo.pem")
	if err := os.WriteFile(customCertPath, []byte("-----BEGIN CERTIFICATE-----\nCUSTOM\n-----END CERTIFICATE-----\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.ENV_REPO_CA_FILE, customCertPath)

	cfg := DeviceConfig{ConnectID: "id1", ConnectKey: "key1"}
	cmd, err := BuildOnboardingCommand(cfg, testSystemSettingsStore())
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(cmd, "printf '%s\\n' 'CUSTOM' >> /etc/ssl/certs/ca-certificates.crt") {
		t.Errorf("command must append the OWC_REPO_CA_FILE cert to the CA bundle: %s", cmd)
	}
	if !strings.Contains(cmd, "printf '%s\\n' 'CUSTOM' >> /etc/controller-agent/certs/repo.ca.crt") {
		t.Errorf("command must persist the OWC_REPO_CA_FILE cert to repo.ca.crt for the firstboot reinstall: %s", cmd)
	}
	if strings.Contains(cmd, "ROOTCA") {
		t.Errorf("command must not append the root CA when OWC_REPO_CA_FILE is set: %s", cmd)
	}
}

func TestBuildOnboardingRepoCertFileMissing(t *testing.T) {
	t.Setenv(config.ENV_REPO_CA_FILE, "/nonexistent/repo.pem")
	cfg := DeviceConfig{ConnectID: "id1", ConnectKey: "key1"}
	if _, err := BuildOnboardingCommand(cfg, testSystemSettingsStore()); err == nil {
		t.Fatal("expected an error when OWC_REPO_CA_FILE points at a missing file")
	}
}

// TestBuildOnboardingCommandInvokesSetupScriptViaSh guards a real bug: curl
// doesn't set the execute bit on what it downloads, so executing
// /tmp/setup.sh directly would fail with "Permission denied" on a real
// device. Must be invoked via `sh` instead.
func TestBuildOnboardingCommandInvokesSetupScriptViaSh(t *testing.T) {
	cfg := DeviceConfig{ConnectID: "id1", ConnectKey: "key1"}
	cmd, _ := BuildOnboardingCommand(cfg, testSystemSettingsStore())

	if !strings.Contains(cmd, " sh /tmp/setup.sh") {
		t.Errorf("expected the fetched setup script to be invoked via `sh`, not executed directly: %s", cmd)
	}
	if strings.Contains(cmd, "| /tmp/setup.sh") {
		t.Errorf("setup script must not be executed directly (curl doesn't set +x): %s", cmd)
	}
}

// TestBuildOnboardingCommandInstallsFetchTools guards that curl and a real
// base64 decoder are present before the fetch/pipe steps run - a stock
// OpenWrt image ships neither by default.
func TestBuildOnboardingCommandInstallsFetchTools(t *testing.T) {
	cfg := DeviceConfig{ConnectID: "id1", ConnectKey: "key1"}
	cmd, _ := BuildOnboardingCommand(cfg, testSystemSettingsStore())

	if !strings.HasPrefix(cmd, "apk update && apk add curl") {
		t.Errorf("expected the command to refresh the index and install curl before fetching anything: %s", cmd)
	}
}

func TestRequiredSettingsMissing(t *testing.T) {
	cases := []struct {
		name     string
		settings types.EffectiveGlobalSystemSettings
		want     bool
	}{
		{"both set", types.EffectiveGlobalSystemSettings{DeviceOnboardingPassphrase: "p", DeviceControllerEndpoint: "e"}, false},
		{"missing passphrase", types.EffectiveGlobalSystemSettings{DeviceControllerEndpoint: "e"}, true},
		{"missing endpoint", types.EffectiveGlobalSystemSettings{DeviceOnboardingPassphrase: "p"}, true},
		{"missing both", types.EffectiveGlobalSystemSettings{}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := RequiredSettingsMissing(c.settings); got != c.want {
				t.Errorf("RequiredSettingsMissing(%+v) = %v, want %v", c.settings, got, c.want)
			}
		})
	}
}

// TestBuildOnboardingCommandFailsWhenRequiredSettingsMissing guards that
// BuildOnboardingCommand itself refuses to build a command from incomplete
// system-settings, rather than silently embedding an empty server/passphrase
// a device could never actually connect with.
func TestBuildOnboardingCommandFailsWhenRequiredSettingsMissing(t *testing.T) {
	store := &db.TestMockGlobalSystemSettingsStore{
		ResolveEffectiveGlobalSystemSettingsFunc: func() (types.EffectiveGlobalSystemSettings, error) {
			return types.EffectiveGlobalSystemSettings{DeviceControllerPort: 8883}, nil
		},
	}
	cfg := DeviceConfig{ConnectID: "id1", ConnectKey: "key1"}
	if _, err := BuildOnboardingCommand(cfg, store); err == nil {
		t.Fatal("expected an error when the endpoint/passphrase are both unset")
	}
}

func TestIssueDeviceConfigSignsCertForConnectID(t *testing.T) {
	ca := testCA(t)
	clientCertDir := t.TempDir()

	cfg, err := IssueDeviceConfig(ca, clientCertDir, "connect-42", "connect-key", "root-ca-pem")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if cfg.ConnectID != "connect-42" || cfg.ConnectKey != "connect-key" {
		t.Errorf("unexpected identity fields in config: %+v", cfg)
	}
	if cfg.CACertPEM != "root-ca-pem" {
		t.Errorf("expected the passed-in root CA cert to be embedded verbatim, got %q", cfg.CACertPEM)
	}
	if cfg.ClientCert == "" || cfg.ClientKey == "" {
		t.Errorf("expected a signed client cert/key to be returned")
	}
}

func TestIssueDeviceConfigPersistsClientCert(t *testing.T) {
	ca := testCA(t)
	clientCertDir := t.TempDir()

	cfg, err := IssueDeviceConfig(ca, clientCertDir, "connect-42", "connect-key", "root-ca-pem")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	gotCert, err := os.ReadFile(filepath.Join(clientCertDir, "clients", "connect-42.crt"))
	if err != nil {
		t.Fatalf("expected client cert to be written to disk: %v", err)
	}
	if string(gotCert) != cfg.ClientCert {
		t.Errorf("written cert does not match the one returned in DeviceConfig")
	}
}
