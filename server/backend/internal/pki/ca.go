// Package pki issues per-device mTLS client-certificates at onboarding time
// (see Design.md: "encrypted MQTT ... with PKI and client-cert-auth"). The
// root of trust is an external PKI: the service is only ever handed an
// already-signed intermediate sub-CA (cert + key) and uses it to dynamically
// sign client certs, so it never generates its own root.
//
// Keys are ECDSA. The CA signing keys (root + sub-CA) use NIST P-521
// (~256-bit classical) because they are long-lived and sign everything; the
// leaf keys (server + client certificates) use P-384 (~192-bit) - a balance
// of strength and per-device handshake cost. ECDSA is chosen over Ed25519
// for its much broader X.509/TLS-client-cert support across the constrained
// TLS stacks OpenWRT devices actually run (mbedTLS via lua-eco, wolfSSL,
// OpenSSL) - Ed25519 client-cert support on those is patchier. The signature
// hash follows the signer's own curve automatically (Go pairs P-384 with
// SHA-384, P-521 with SHA-512). No ECDSA curve is post-quantum: Shor's
// algorithm breaks the elliptic-curve discrete-log problem regardless of size.
package pki

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

const (
	caValidity     = 100 * 365 * 24 * time.Hour
	clientValidity = 30 * 365 * 24 * time.Hour
	caCommonName   = "OpenWRT Controller CA"
)

var (
	// caCurve is the curve for the CA signing keys (root + sub-CA): the
	// strongest curve here, since these keys are long-lived and sign every
	// other certificate.
	caCurve = elliptic.P521()
	// leafCurve is the curve for leaf keys (server + client certificates):
	// strong enough, and cheaper to handshake on low-CPU devices.
	leafCurve = elliptic.P384()
)

// CA holds the certificate + private key used to sign device client certs.
type CA struct {
	Cert *x509.Certificate
	Key  *ecdsa.PrivateKey
}

// LoadCA loads the sub-CA cert + key handed to the service by the external
// PKI. Unlike a self-owned root, it is never generated on demand - if either
// file is missing, that's a provisioning error and LoadCA fails instead of
// fabricating a substitute that wouldn't chain to the real root anyone else trusts.
func LoadCA(certPath, keyPath string) (*CA, error) {
	certPEM, err := os.ReadFile(certPath)
	if err != nil {
		return nil, err
	}
	keyPEM, err := os.ReadFile(keyPath)
	if err != nil {
		return nil, err
	}

	key, err := parseECKeyPEM(keyPEM)
	if err != nil {
		return nil, fmt.Errorf("pki: failed to parse CA key: %w", err)
	}
	cert, err := findMatchingCertPEM(certPEM, key)
	if err != nil {
		return nil, fmt.Errorf("pki: failed to parse CA cert: %w", err)
	}

	return &CA{Cert: cert, Key: key}, nil
}

// GenerateCA creates + persists a fresh self-signed CA: the root of a PKI the
// controller creates for itself (Bootstrap), and what tests and dev tooling use
// to get a throwaway CA. With an external PKI the sub-CA is simply loaded via LoadCA.
func GenerateCA(certPath, keyPath string) (*CA, error) {
	key, err := ecdsa.GenerateKey(caCurve, rand.Reader)
	if err != nil {
		return nil, err
	}

	serial, err := randomSerial()
	if err != nil {
		return nil, err
	}

	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: caCommonName},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(caValidity),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}

	certDER, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return nil, err
	}

	cert, err := x509.ParseCertificate(certDER)
	if err != nil {
		return nil, err
	}

	if err = persistPEM(certPath, "CERTIFICATE", certDER, 0o644); err != nil {
		return nil, err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, err
	}
	if err = persistPEM(keyPath, "EC PRIVATE KEY", keyDER, 0o600); err != nil {
		return nil, err
	}

	return &CA{Cert: cert, Key: key}, nil
}

// SignClientCert issues a new client certificate for the given device
// identity (Common Name = connect_id, see Design.md's "Device Identity").
// Returns the certificate and private key, both PEM-encoded.
func (ca *CA) SignClientCert(commonName string) (certPEM string, keyPEM string, err error) {
	if commonName == "" {
		return "", "", errors.New("pki: commonName must not be empty")
	}

	key, err := ecdsa.GenerateKey(leafCurve, rand.Reader)
	if err != nil {
		return "", "", err
	}

	serial, err := randomSerial()
	if err != nil {
		return "", "", err
	}

	template := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: commonName},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(clientValidity),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}

	certDER, err := x509.CreateCertificate(rand.Reader, template, ca.Cert, &key.PublicKey, ca.Key)
	if err != nil {
		return "", "", err
	}

	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return "", "", err
	}

	certPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER}))
	keyPEM = string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
	return certPEM, keyPEM, nil
}

// WriteClientCert persists a signed client cert + key to disk under
// dir/clients/ as <id>.{crt,key} (id is the connect_id the cert was issued
// for, dir the sub-CA's own directory) - so issued certs survive a restart
// for later lookup/revocation, even though the PEM content itself is what's
// actually handed to the device (inline, via the onboarding command).
func WriteClientCert(dir, id, certPEM, keyPEM string) error {
	clientsDir := filepath.Join(dir, "clients")
	if err := os.MkdirAll(clientsDir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(clientsDir, id+".crt"), []byte(certPEM), 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(clientsDir, id+".key"), []byte(keyPEM), 0o600)
}

// CACertPEM returns the CA certificate, PEM-encoded - this is what devices
// need to verify the server's cert chain (bundled into the onboarding config).
func (ca *CA) CACertPEM() string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ca.Cert.Raw}))
}

func randomSerial() (*big.Int, error) {
	limit := new(big.Int).Lsh(big.NewInt(1), 128)
	return rand.Int(rand.Reader, limit)
}

func parseCertPEM(data []byte) (*x509.Certificate, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("no PEM block found")
	}
	return x509.ParseCertificate(block.Bytes)
}

// findMatchingCertPEM scans every CERTIFICATE block in data - which may be a
// lone cert or a chain bundle - and returns whichever one
// is the actual keypair match for key. This makes LoadCA tolerant of being
// pointed at the wrong file in a chain: it just picks the right cert out of
// it instead of silently pairing the wrong cert with the right key (which
// would sign certs that don't verify against anything).
func findMatchingCertPEM(data []byte, key *ecdsa.PrivateKey) (*x509.Certificate, error) {
	rest := data
	found := false
	for {
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			continue
		}
		found = true
		pub, ok := cert.PublicKey.(*ecdsa.PublicKey)
		if ok && pub.Equal(&key.PublicKey) {
			return cert, nil
		}
	}
	if !found {
		return nil, errors.New("no PEM certificate found")
	}
	return nil, errors.New("no certificate in file matches the given key")
}

// parseECKeyPEM accepts both PEM encodings an external PKI's sub-CA key
// might arrive in: legacy SEC1 ("EC PRIVATE KEY") and PKCS8 ("PRIVATE KEY") -
// OpenSSL 3.x emits PKCS8, not SEC1.
func parseECKeyPEM(data []byte) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("no PEM block found")
	}

	if key, err := x509.ParseECPrivateKey(block.Bytes); err == nil {
		return key, nil
	}

	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	ecKey, ok := key.(*ecdsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("pki: expected an EC private key, got %T", key)
	}
	return ecKey, nil
}

func persistPEM(path, pemType string, der []byte, perm os.FileMode) error {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	defer f.Close()
	return pem.Encode(f, &pem.Block{Type: pemType, Bytes: der})
}
