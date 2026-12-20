package pki

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	subCACommonName = "OpenWRT Controller Sub-CA"
	serverValidity  = 10 * 365 * 24 * time.Hour
)

// BootstrapPaths are the six files of the controller's own PKI, the same ones an
// external PKI hands over: a root CA (devices trust it to verify the server), a
// sub-CA (signs the device client certificates, and is what the broker verifies
// them against) and the server certificate (signed by the root; used by the HTTPS
// API and the MQTT broker).
type BootstrapPaths struct {
	RootCert, RootKey     string
	SubCert, SubKey       string
	ServerCert, ServerKey string
}

// BootstrapPathsFor derives the root CA key path from the root CA cert path
// (ca.crt -> ca.key) and takes the rest as configured.
func BootstrapPathsFor(rootCert, subCert, subKey, serverCert, serverKey string) BootstrapPaths {
	return BootstrapPaths{
		RootCert: rootCert, RootKey: strings.TrimSuffix(rootCert, filepath.Ext(rootCert)) + ".key",
		SubCert: subCert, SubKey: subKey,
		ServerCert: serverCert, ServerKey: serverKey,
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func pairState(cert, key string) (present bool, err error) {
	_, certErr := os.Stat(cert)
	_, keyErr := os.Stat(key)
	switch {
	case certErr == nil && keyErr == nil:
		return true, nil
	case os.IsNotExist(certErr) && os.IsNotExist(keyErr):
		return false, nil
	default:
		return false, fmt.Errorf("pki: %s and %s must both exist or both be missing (found only one of them)", cert, key)
	}
}

// Bootstrap creates whatever of the PKI is missing and leaves what exists
// untouched, so it is safe to run on every start: a first start creates all
// three (root CA, sub-CA, server certificate), a later one does nothing, and
// deleting only the server certificate and key re-issues just that (e.g. for a
// new hostname) - devices keep trusting the same root. It refuses to continue
// when a pair is half there, or when the root CA is gone but anything signed by
// it is not: a new root would not match the sub-CA or server certificate.
// hosts are the DNS names and IP addresses the server certificate is valid for.
// created lists the files it wrote.
func Bootstrap(p BootstrapPaths, hosts []string) (created []string, err error) {
	// The root CA's key may be absent on purpose: an external PKI keeps it offline and
	// hands over only ca.crt. That is fine as long as nothing is left to sign.
	rootCertOnly := exists(p.RootCert) && !exists(p.RootKey)
	root := exists(p.RootCert) && exists(p.RootKey)
	if !root && !rootCertOnly && exists(p.RootKey) {
		return nil, fmt.Errorf("pki: %s exists but %s does not", p.RootKey, p.RootCert)
	}
	sub, err := pairState(p.SubCert, p.SubKey)
	if err != nil {
		return nil, err
	}
	server, err := pairState(p.ServerCert, p.ServerKey)
	if err != nil {
		return nil, err
	}
	if !root && !rootCertOnly && (sub || server) {
		return nil, errors.New("pki: the root CA is missing but the sub-CA or the server certificate exists - a new root would not match them; restore the root CA or remove the other files too")
	}
	if (root || rootCertOnly) && sub && server {
		return nil, nil
	}
	if rootCertOnly {
		return nil, fmt.Errorf("pki: the sub-CA or the server certificate is missing and cannot be issued: the root CA's key %s is not there (an external PKI keeps it offline - provide all of the files)", p.RootKey)
	}

	var rootCA *CA
	if root {
		if rootCA, err = LoadCA(p.RootCert, p.RootKey); err != nil {
			return nil, fmt.Errorf("pki: failed to load the existing root CA: %w", err)
		}
	} else {
		if rootCA, err = GenerateCA(p.RootCert, p.RootKey); err != nil {
			return nil, err
		}
		created = append(created, p.RootCert, p.RootKey)
	}

	if !sub {
		if err = issueSubCA(rootCA, p.SubCert, p.SubKey); err != nil {
			return created, err
		}
		created = append(created, p.SubCert, p.SubKey)
	}
	if !server {
		if err = issueServerCert(rootCA, p.ServerCert, p.ServerKey, hosts); err != nil {
			return created, err
		}
		created = append(created, p.ServerCert, p.ServerKey)
	}
	return created, nil
}

func issueSubCA(root *CA, certPath, keyPath string) error {
	key, err := ecdsa.GenerateKey(caCurve, rand.Reader)
	if err != nil {
		return err
	}
	serial, err := randomSerial()
	if err != nil {
		return err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: subCACommonName},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(caValidity),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, root.Cert, &key.PublicKey, root.Key)
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	if err = persistPEM(certPath, "CERTIFICATE", der, 0o644); err != nil {
		return err
	}
	return persistPEM(keyPath, "EC PRIVATE KEY", keyDER, 0o600)
}

func issueServerCert(root *CA, certPath, keyPath string, hosts []string) error {
	var dnsNames []string
	var ips []net.IP
	for _, h := range hosts {
		h = strings.TrimSpace(h)
		if h == "" {
			continue
		}
		if ip := net.ParseIP(h); ip != nil {
			ips = append(ips, ip)
		} else {
			dnsNames = append(dnsNames, h)
		}
	}
	if len(dnsNames) == 0 && len(ips) == 0 {
		return errors.New("pki: the server certificate needs at least one host name or IP address")
	}
	cn := "OpenWRT Controller"
	if len(dnsNames) > 0 {
		cn = dnsNames[0]
	}

	key, err := ecdsa.GenerateKey(leafCurve, rand.Reader)
	if err != nil {
		return err
	}
	serial, err := randomSerial()
	if err != nil {
		return err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: cn},
		DNSNames:     dnsNames,
		IPAddresses:  ips,
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(serverValidity),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, root.Cert, &key.PublicKey, root.Key)
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	if err = persistPEM(certPath, "CERTIFICATE", der, 0o644); err != nil {
		return err
	}
	return persistPEM(keyPath, "EC PRIVATE KEY", keyDER, 0o600)
}
