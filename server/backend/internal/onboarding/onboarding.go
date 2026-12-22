// Package onboarding builds the copy-paste onboarding command described in
// Design.md's "Client-Side" section: a single shell command, containing a
// base64-encoded config blob, that the user runs on a fresh OpenWRT device.
package onboarding

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"fmt"
	"os"
	"strings"

	"controller/internal/agent"
	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/pki"
	"controller/internal/types"
	"controller/internal/util"
)

// Setup script: the URL (config.GetSetupScriptURL) is the hosted onboarding script (apk/setup.sh, served
// from the apk repo - the public mirror or a custom/local one) that does the
// actual work: trust the repo key, install the package, and lay out
// /etc/config/controller-agent + /etc/controller-agent/certs/* from the piped
// config blob. Fetching it separately - rather than embedding all of that in
// the onboarding command itself - is what lets the command below carry only
// the encrypted config blob. The blob carries the device-specific identity
// *and* the repo URL / signing pubkey / agent compatibility line setup.sh
// needs (see BuildConfigBlob), so those values ride through encrypted too.
//
// The repo is selected with config.ENV_REPO_URL (a custom/local repository)
// or config.ENV_REPO_MIRROR (the public mirror), for anyone who hosts the
// repo itself.
// DeviceConfig is the payload embedded (base64-encoded) in the onboarding
// command - everything the agent needs to reach and authenticate to the
// controller.
type DeviceConfig struct {
	ConnectID  string
	ConnectKey string
	CACertPEM  string
	ClientCert string
	ClientKey  string
}

// BuildConfigBlob renders the UCI-ish key=value blob that gets base64-encoded
// into the onboarding command. Certificates are themselves base64-encoded
// inline so the whole thing survives being passed as a single shell argument.
func BuildConfigBlob(cfg DeviceConfig, systemSettings types.EffectiveGlobalSystemSettings) string {
	var b strings.Builder
	fmt.Fprintf(&b, "server=%s\n", systemSettings.DeviceControllerEndpoint)
	fmt.Fprintf(&b, "server_port=%d\n", systemSettings.DeviceControllerPort)
	fmt.Fprintf(&b, "connect_id=%s\n", cfg.ConnectID)
	fmt.Fprintf(&b, "connect_key=%s\n", cfg.ConnectKey)
	fmt.Fprintf(&b, "ca_cert=%s\n", base64.StdEncoding.EncodeToString([]byte(cfg.CACertPEM)))
	fmt.Fprintf(&b, "client_cert=%s\n", base64.StdEncoding.EncodeToString([]byte(cfg.ClientCert)))
	fmt.Fprintf(&b, "client_key=%s\n", base64.StdEncoding.EncodeToString([]byte(cfg.ClientKey)))
	// The repo URL, signing pubkey and agent compatibility line ride inside the
	// encrypted blob (rather than as plaintext in the onboarding command) so the
	// command stays short and these values aren't exposed/tamperable in transit.
	fmt.Fprintf(&b, "repo_url=%s\n", systemSettings.RepoURL)
	fmt.Fprintf(&b, "repo_pubkey_b64=%s\n", systemSettings.RepoSigningPubkeyB64)
	fmt.Fprintf(&b, "agent_compat=%s\n", agent.ExpectedVersion)
	return b.String()
}

// RequiredSettingsMissing reports whether the given effective global-system
// settings are missing what BuildOnboardingCommand requires to actually
// generate an onboarding command - shared with the WebUI's own readiness
// check (internal/apiserver/settings.HandleGlobalSystemGet's
// "onboarding_blocked" field) so the two can never drift apart.
func RequiredSettingsMissing(s types.EffectiveGlobalSystemSettings) bool {
	return s.DeviceOnboardingPassphrase == "" || s.DeviceControllerEndpoint == ""
}

// BuildEncryptedConfigBlob returns the base64-encoded, AES-256-encrypted
// config blob (gzip'd BuildConfigBlob, encrypted with the onboarding
// passphrase) that BuildOnboardingCommand embeds between `echo ` and
// ` | sh /tmp/setup.sh`. Exposed separately so the WebUI's add-device
// dialog can also show the raw blob for manual onboarding (docs_dev/Install.md's
// "onboarding.txt", piped into setup.sh) - the two must be the exact
// same value, so they share this one function.
func BuildEncryptedConfigBlob(cfg DeviceConfig, store db.GlobalSystemSettingsStore) (string, error) {
	systemSettings, err := store.ResolveEffectiveGlobalSystemSettings()
	if err != nil {
		return "", err
	}
	return encryptConfigBlob(cfg, systemSettings)
}

// encryptConfigBlob is BuildEncryptedConfigBlob's core, separated out so
// BuildOnboarding can resolve the effective settings once and reuse them
// (for the blob, the setup-script URL and the repo CA cert) instead of
// resolving them several times.
func encryptConfigBlob(cfg DeviceConfig, systemSettings types.EffectiveGlobalSystemSettings) (string, error) {
	if RequiredSettingsMissing(systemSettings) {
		return "", fmt.Errorf("Required System-Settings are unset: Device-Controller-Endpoint and/or Device-Onboarding-Passphrase")
	}

	configBlob := BuildConfigBlob(cfg, systemSettings)

	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write([]byte(configBlob)); err != nil {
		return "", err
	}
	// Close (not just Write) flushes the final compressed block - a
	// discarded error here would silently truncate the blob client/
	// setup.sh's `zcat` decompresses, since bytes.Buffer.Write itself never
	// fails but Close's DEFLATE-finalization step still can.
	if err := zw.Close(); err != nil {
		return "", err
	}

	return util.EncryptAES256OpenSSL(buf.Bytes(), systemSettings.DeviceOnboardingPassphrase)
}

// onboardingBlobChunkSize caps each line of the onboarding command. The blob
// is written to /tmp/onboarding.txt in chunks rather than as one giant
// `echo <blob>` argument, because a single very long line gets truncated when
// copy-pasted into a terminal (or by a terminal's line buffer) - the blob is
// several hundred base64 characters once certs are in it.
const onboardingBlobChunkSize = 160

// BuildOnboarding computes the encrypted config blob once and returns both it
// and the full onboarding command built around it - callers wanting both (the
// create API returns the command for copy-paste onboarding and the blob for
// manual onboarding) must use this rather than calling BuildOnboardingCommand
// and BuildEncryptedConfigBlob separately, which would encrypt twice and
// produce two different (both valid, but needlessly distinct) ciphertexts.
func BuildOnboarding(cfg DeviceConfig, store db.GlobalSystemSettingsStore) (command, blob string, err error) {
	systemSettings, err := store.ResolveEffectiveGlobalSystemSettings()
	if err != nil {
		return "", "", err
	}
	blob, err = encryptConfigBlob(cfg, systemSettings)
	if err != nil {
		return "", "", err
	}

	repoCert, err := repoCertPEM(systemSettings.RepoCAFile)
	if err != nil {
		return "", "", err
	}
	setupScriptURL := strings.TrimSuffix(systemSettings.RepoURL, "/") + "/setup.sh"

	// `apk update` first: a fresh device may not have fetched the OpenWrt feed
	// index yet, and `apk add curl` would fail on a stale/empty one.
	lines := []string{"apk update && apk add curl"}

	// The repo (setup.sh + the apk feed) is served over HTTPS with a cert the
	// device has to trust - normally the controller's own auto-generated root
	// CA (ca.crt, which signs the api.crt nginx serves), or a separate cert/CA
	// the operator points OWC_REPO_CA_FILE at. Append it to the device's CA
	// bundle (/etc/ssl/certs/ca-certificates.crt) so both curl (setup.sh) and a
	// plain `apk update` trust it through their default trust store - no
	// --cacert/SSL_CERT_FILE needed. It is also persisted under the agent's kept
	// cert dir (/etc/controller-agent/certs/repo.ca.crt) because the bundle
	// itself is *not* kept across sysupgrade (see /lib/upgrade/keep.d/
	// controller-agent) - freezing it would break the official OpenWrt feeds
	// once upstream CAs rotate - so the firstboot reinstall re-injects that
	// persisted copy into the new image's fresh bundle.
	if repoCert != "" {
		lines = append(lines, "mkdir -p /etc/ssl/certs /etc/controller-agent/certs")
		lines = append(lines, "chmod 700 /etc/controller-agent/certs")
		lines = append(lines, "printf '\\n' >> /etc/ssl/certs/ca-certificates.crt")
		pemLines := strings.Split(strings.TrimSpace(repoCert), "\n")
		for _, pemLine := range pemLines {
			lines = append(lines, fmt.Sprintf("printf '%%s\\n' '%s' >> /etc/ssl/certs/ca-certificates.crt", pemLine))
		}
		for i, pemLine := range pemLines {
			op := ">"
			if i > 0 {
				op = ">>"
			}
			lines = append(lines, fmt.Sprintf("printf '%%s\\n' '%s' %s /etc/controller-agent/certs/repo.ca.crt", pemLine, op))
		}
		// repo.ca.crt is a trust anchor re-injected into the system CA bundle,
		// so it must never be writable by an unprivileged user (a local attacker
		// could otherwise plant their own CA and MITM every TLS connection).
		lines = append(lines, "chmod 600 /etc/controller-agent/certs/repo.ca.crt")
	}

	lines = append(lines, fmt.Sprintf("curl -sSL '%s' -o /tmp/setup.sh", setupScriptURL))

	for i, chunk := range chunkString(blob, onboardingBlobChunkSize) {
		op := ">"
		if i > 0 {
			op = ">>"
		}
		lines = append(lines, fmt.Sprintf("printf '%%s' '%s' %s /tmp/onboarding.txt", chunk, op))
	}
	// cat the reassembled blob into setup.sh. The temp file is left behind on
	// purpose: it's the (encrypted) blob, already on the device, so keeping it
	// makes troubleshooting a failed onboarding easier.
	lines = append(lines, "cat /tmp/onboarding.txt | sh /tmp/setup.sh")
	command = strings.Join(lines, "\n")
	return command, blob, nil
}

// chunkString splits s into slices of at most size bytes (the blob is base64,
// so each character is a single byte and byte-slicing is safe).
func chunkString(s string, size int) []string {
	var chunks []string
	for len(s) > size {
		chunks = append(chunks, s[:size])
		s = s[size:]
	}
	if len(s) > 0 {
		chunks = append(chunks, s)
	}
	return chunks
}

// repoCertPEM returns the repo's TLS trust anchor to embed in the onboarding
// command: repoCAFile (the resolved OWC_REPO_CA_FILE path) when the operator
// supplies a custom cert, falling back to the controller's own auto-generated
// root CA (OWC_ROOT_CA_CERT, the ca.crt that signs the api.crt nginx serves
// the repo with - the server cert itself is a leaf and can't be used as a
// trust anchor). Empty when neither path is configured (tests, or a
// misconfigured controller), in which case the command fetches setup.sh
// without --cacert.
func repoCertPEM(repoCAFile string) (string, error) {
	path := repoCAFile
	if path == "" {
		path = config.GetRootCACert()
	}
	if path == "" {
		return "", nil
	}
	pem, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("cannot read the repo CA certificate %q (OWC_REPO_CA_FILE, or OWC_ROOT_CA_CERT as fallback): %w", path, err)
	}
	return string(pem), nil
}

// BuildOnboardingCommand renders the full copy-paste command a user runs on
// the device: install the tools the fetch itself needs, download
// the setup script URL, and pipe the base64-encoded config blob into it - see
// the setup script URL's doc comment for why the actual apk-trust/feed/install
// logic lives there instead of here.
//
// OpenWrt >=25 (main branch) ships apk only - 24.10 and earlier are opkg
// only, and the two are mutually exclusive per device, so this project
// only supports apk-based devices (see CHANGELOG.md's "Known gaps": re-add
// opkg support if an existing pre-25 fleet ever needs onboarding).
func BuildOnboardingCommand(cfg DeviceConfig, store db.GlobalSystemSettingsStore) (string, error) {
	command, _, err := BuildOnboarding(cfg, store)
	return command, err
}

// IssueDeviceConfig signs a fresh client cert for connectID, persists it to
// clientCertDir (see pki.WriteClientCert) and assembles the DeviceConfig
// ready to be handed to BuildOnboardingCommand.
//
// rootCACertPEM - not ca.CACertPEM() - is what's embedded as the device's
// trust anchor: the device only ever verifies the *server's* TLS cert (the
// embedded broker's, signed directly by the root), never another device's, so
// the sub-CA ca holds is the wrong thing to hand it here - it wouldn't verify
// the broker's cert at all.
func IssueDeviceConfig(ca *pki.CA, clientCertDir, connectID, connectKey, rootCACertPEM string) (DeviceConfig, error) {
	clientCert, clientKey, err := ca.SignClientCert(connectID)
	if err != nil {
		return DeviceConfig{}, err
	}

	if err := pki.WriteClientCert(clientCertDir, connectID, clientCert, clientKey); err != nil {
		return DeviceConfig{}, err
	}

	return DeviceConfig{
		ConnectID:  connectID,
		ConnectKey: connectKey,
		CACertPEM:  rootCACertPEM,
		ClientCert: clientCert,
		ClientKey:  clientKey,
	}, nil
}
