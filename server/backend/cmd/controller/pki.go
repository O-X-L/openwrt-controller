package main

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"controller/internal/config"
	"controller/internal/pki"
)

// ensurePKI creates the controller's own PKI on first start when
// config.GetPKIAutoInit is set (the container image turns it on): a root CA,
// a sub-CA and a server certificate for the device endpoint, localhost and
// any extra hostnames. It never replaces what already exists. With an
// external PKI (auto-init off) this is a no-op and loadPKI takes over.
func ensurePKI() error {
	if !config.GetPKIAutoInit() {
		return nil
	}

	if config.GetPKIRootCACert() == "" || config.GetTLSCert() == "" || config.GetTLSKey() == "" {
		return fmt.Errorf("%s needs %s, %s and %s (where to put the files)",
			config.ENV_PKI_AUTO_INIT, config.ENV_ROOT_CA_CERT, config.ENV_TLS_CERT, config.ENV_TLS_KEY)
	}
	if os.Getenv(config.ENV_DEVICE_CONTROLLER_ENDPOINT) == "" {
		return fmt.Errorf("%s must be set with %s: it is the name devices connect to, and the server certificate is created for it",
			config.ENV_DEVICE_CONTROLLER_ENDPOINT, config.ENV_PKI_AUTO_INIT)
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

// loadPKI loads the signing sub-CA, derives where issued device client-certs
// live (next to the sub-CA), and reads the root CA PEM that devices are
// handed as their trust anchor (see internal/onboarding.IssueDeviceConfig) -
// the root, not the sub-CA, because a device only ever verifies the server's
// TLS cert. Returns the values apiserver.NewServer needs.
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
