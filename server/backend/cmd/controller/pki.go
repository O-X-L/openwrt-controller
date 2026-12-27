package main

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"controller/internal/config"
	"controller/internal/pki"
)

// validateRequiredEnv fails fast on a missing required env var, before any startup work - so a
// misconfigured install fails immediately.
func validateRequiredEnv() error {
	if config.GetDeviceControllerEndpoint() == "" {
		return fmt.Errorf("%s must be set: it is the DNS name or IP address devices reach the controller by, and the server certificate is created for it",
			config.ENV_DEVICE_CONTROLLER_ENDPOINT)
	}
	if config.GetDeviceOnboardingPassphrase() == "" {
		return fmt.Errorf("%s must be set: it encrypts the onboarding commands for new devices - pick a long random value",
			config.ENV_DEVICE_ONBOARDING_PASSPHRASE)
	}
	return nil
}

// ensurePKI creates the controller's PKI on first start when GetPKIAutoInit is set: root CA, sub-CA
// and a server cert for the endpoint + localhost + extra hostnames. Never replaces existing files;
// with auto-init off it's a no-op and loadPKI takes over.
func ensurePKI() error {
	if !config.GetPKIAutoInit() {
		return nil
	}

	if config.GetPKIRootCACert() == "" || config.GetTLSCert() == "" || config.GetTLSKey() == "" {
		return fmt.Errorf("%s needs %s, %s and %s (where to put the files)",
			config.ENV_PKI_AUTO_INIT, config.ENV_ROOT_CA_CERT, config.ENV_TLS_CERT, config.ENV_TLS_KEY)
	}

	hosts := append([]string{config.GetDeviceControllerEndpoint(), "localhost", "127.0.0.1"}, config.GetTLSExtraHostnames()...)
	paths := pki.BootstrapPathsFor(config.GetPKIRootCACert(), config.GetCACertPath(), config.GetCAKeyPath(), config.GetTLSCert(), config.GetTLSKey())
	created, err := pki.Bootstrap(paths, hosts)
	if err != nil {
		return fmt.Errorf("failed to create the PKI: %w", err)
	}
	if len(created) > 0 {
		slog.Info("created the PKI (devices trust the root CA)", "root_ca", config.GetPKIRootCACert(), "server_cert_hosts", hosts, "files", created)
	}
	return nil
}

// loadPKI loads the signing sub-CA, derives the device client-cert dir, and reads the root CA PEM
// handed to devices as trust anchor (see internal/onboarding.IssueDeviceConfig) - the root, not the
// sub-CA, since a device only verifies the server cert.
func loadPKI() (ca *pki.CA, clientCertDir, rootCACertPEM string, err error) {
	ca, err = pki.LoadCA(config.GetCACertPath(), config.GetCAKeyPath())
	if err != nil {
		return nil, "", "", fmt.Errorf("failed to load sub-CA (provision it with an external PKI, or set %s=true to let the controller create one): %w", config.ENV_PKI_AUTO_INIT, err)
	}
	clientCertDir = filepath.Dir(config.GetCACertPath())

	rootCACertPath := config.GetPKIRootCACert()
	if rootCACertPath == "" {
		return nil, "", "", fmt.Errorf("%s must be set - devices need the root CA to verify the server's TLS cert", config.ENV_ROOT_CA_CERT)
	}
	rootCACertBytes, err := os.ReadFile(rootCACertPath)
	if err != nil {
		return nil, "", "", fmt.Errorf("failed to read root CA cert: %w", err)
	}

	return ca, clientCertDir, string(rootCACertBytes), nil
}
