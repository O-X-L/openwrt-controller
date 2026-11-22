package pki

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGenerateAndLoadCA(t *testing.T) {
	dir := t.TempDir()
	certPath := filepath.Join(dir, "ca.crt")
	keyPath := filepath.Join(dir, "ca.key")

	ca, err := GenerateCA(certPath, keyPath)
	if err != nil {
		t.Fatalf("unexpected error creating CA: %v", err)
	}
	if !ca.Cert.IsCA {
		t.Fatalf("expected generated cert to be a CA cert")
	}

	// Loading it back must return the SAME CA (persisted to disk), not a new one.
	loaded, err := LoadCA(certPath, keyPath)
	if err != nil {
		t.Fatalf("unexpected error loading CA: %v", err)
	}
	if loaded.Cert.SerialNumber.Cmp(ca.Cert.SerialNumber) != 0 {
		t.Fatalf("expected loaded CA to have the same serial as the created one")
	}
}

// External PKI tooling (e.g. OpenSSL 3.x) writes EC private keys as PKCS8
// ("PRIVATE KEY"), not the legacy SEC1 ("EC PRIVATE KEY") format LoadCA used to require.
func TestLoadCAAcceptsPKCS8Key(t *testing.T) {
	dir := t.TempDir()
	certPath := filepath.Join(dir, "subca.crt")
	keyPath := filepath.Join(dir, "subca.key")

	key, err := ecdsa.GenerateKey(caCurve, rand.Reader)
	if err != nil {
		t.Fatalf("unexpected error generating key: %v", err)
	}
	serial, err := randomSerial()
	if err != nil {
		t.Fatalf("unexpected error generating serial: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "test sub-CA"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(caValidity),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	certDER, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("unexpected error creating cert: %v", err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("unexpected error marshalling PKCS8 key: %v", err)
	}

	if err = os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER}), 0o644); err != nil {
		t.Fatalf("unexpected error writing cert: %v", err)
	}
	if err = os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatalf("unexpected error writing key: %v", err)
	}

	ca, err := LoadCA(certPath, keyPath)
	if err != nil {
		t.Fatalf("expected LoadCA to accept a PKCS8-encoded EC key: %v", err)
	}
	if ca.Key.D.Cmp(key.D) != 0 {
		t.Errorf("loaded key does not match the original")
	}
}

func TestLoadCAFailsWhenNotProvisioned(t *testing.T) {
	dir := t.TempDir()

	// An external PKI must provision the sub-CA in advance - LoadCA must
	// never silently fabricate a substitute that wouldn't chain to the real
	// root anyone else trusts.
	if _, err := LoadCA(filepath.Join(dir, "subca.crt"), filepath.Join(dir, "subca.key")); err == nil {
		t.Fatalf("expected LoadCA to fail when the sub-CA files don't exist")
	}
}

// LoadCA must tolerate being pointed at a chain bundle rather than a lone cert - it should find and use
// whichever cert in the file actually matches the key, not just the first
// block (which could be the root, wrongly paired with the sub-CA's key).
func TestLoadCATolerantOfChainBundle(t *testing.T) {
	dir := t.TempDir()
	rootCertPath := filepath.Join(dir, "root.crt")
	rootKeyPath := filepath.Join(dir, "root.key")
	if _, err := GenerateCA(rootCertPath, rootKeyPath); err != nil {
		t.Fatalf("unexpected error creating root CA: %v", err)
	}

	subCertPath := filepath.Join(dir, "sub.crt")
	subKeyPath := filepath.Join(dir, "sub.key")
	sub, err := GenerateCA(subCertPath, subKeyPath)
	if err != nil {
		t.Fatalf("unexpected error creating sub CA: %v", err)
	}

	rootPEM, err := os.ReadFile(rootCertPath)
	if err != nil {
		t.Fatalf("unexpected error reading root cert: %v", err)
	}
	subPEM, err := os.ReadFile(subCertPath)
	if err != nil {
		t.Fatalf("unexpected error reading sub cert: %v", err)
	}

	bundlePath := filepath.Join(dir, "bundle.crt")
	if err := os.WriteFile(bundlePath, append(rootPEM, subPEM...), 0o644); err != nil {
		t.Fatalf("unexpected error writing bundle: %v", err)
	}

	loaded, err := LoadCA(bundlePath, subKeyPath)
	if err != nil {
		t.Fatalf("expected LoadCA to tolerate a chain bundle: %v", err)
	}
	if loaded.Cert.SerialNumber.Cmp(sub.Cert.SerialNumber) != 0 {
		t.Errorf("expected LoadCA to pick the cert matching the key (sub), not the first block in the bundle (root)")
	}
}

func TestSignClientCert(t *testing.T) {
	dir := t.TempDir()
	ca, err := GenerateCA(filepath.Join(dir, "ca.crt"), filepath.Join(dir, "ca.key"))
	if err != nil {
		t.Fatalf("unexpected error creating CA: %v", err)
	}

	certPEM, keyPEM, err := ca.SignClientCert("abc12345")
	if err != nil {
		t.Fatalf("unexpected error signing client cert: %v", err)
	}
	if certPEM == "" || keyPEM == "" {
		t.Fatalf("expected non-empty cert and key PEM")
	}

	cert, err := parseCertPEM([]byte(certPEM))
	if err != nil {
		t.Fatalf("failed to parse signed cert: %v", err)
	}
	if cert.Subject.CommonName != "abc12345" {
		t.Errorf("expected CN 'abc12345', got %q", cert.Subject.CommonName)
	}

	// Verify the signed cert actually chains to the CA.
	pool := x509.NewCertPool()
	pool.AddCert(ca.Cert)
	if _, err = cert.Verify(x509.VerifyOptions{
		Roots:     pool,
		KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
	}); err != nil {
		t.Errorf("signed client cert does not verify against CA: %v", err)
	}
}

func TestSignClientCertRejectsEmptyCommonName(t *testing.T) {
	dir := t.TempDir()
	ca, err := GenerateCA(filepath.Join(dir, "ca.crt"), filepath.Join(dir, "ca.key"))
	if err != nil {
		t.Fatalf("unexpected error creating CA: %v", err)
	}

	if _, _, err = ca.SignClientCert(""); err == nil {
		t.Fatalf("expected error for empty commonName")
	}
}

func TestCACertPEM(t *testing.T) {
	dir := t.TempDir()
	ca, err := GenerateCA(filepath.Join(dir, "ca.crt"), filepath.Join(dir, "ca.key"))
	if err != nil {
		t.Fatalf("unexpected error creating CA: %v", err)
	}

	pemStr := ca.CACertPEM()
	parsed, err := parseCertPEM([]byte(pemStr))
	if err != nil {
		t.Fatalf("CACertPEM() did not produce parseable PEM: %v", err)
	}
	if parsed.SerialNumber.Cmp(ca.Cert.SerialNumber) != 0 {
		t.Errorf("CACertPEM() serial mismatch")
	}
}

func TestWriteClientCert(t *testing.T) {
	dir := t.TempDir()
	ca, err := GenerateCA(filepath.Join(dir, "ca.crt"), filepath.Join(dir, "ca.key"))
	if err != nil {
		t.Fatalf("unexpected error creating CA: %v", err)
	}

	certPEM, keyPEM, err := ca.SignClientCert("abc12345")
	if err != nil {
		t.Fatalf("unexpected error signing client cert: %v", err)
	}

	if err = WriteClientCert(dir, "abc12345", certPEM, keyPEM); err != nil {
		t.Fatalf("unexpected error writing client cert: %v", err)
	}

	gotCert, err := os.ReadFile(filepath.Join(dir, "clients", "abc12345.crt"))
	if err != nil {
		t.Fatalf("expected client cert to be written to disk: %v", err)
	}
	if string(gotCert) != certPEM {
		t.Errorf("written cert does not match signed cert")
	}

	gotKey, err := os.ReadFile(filepath.Join(dir, "clients", "abc12345.key"))
	if err != nil {
		t.Fatalf("expected client key to be written to disk: %v", err)
	}
	if string(gotKey) != keyPEM {
		t.Errorf("written key does not match signed key")
	}
}
