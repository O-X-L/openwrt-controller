package pki

import (
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"
)

func testPaths(dir string) BootstrapPaths {
	return BootstrapPathsFor(
		filepath.Join(dir, "ca.crt"),
		filepath.Join(dir, "subca.crt"), filepath.Join(dir, "subca.key"),
		filepath.Join(dir, "api.crt"), filepath.Join(dir, "api.key"),
	)
}

func readCert(t *testing.T, path string) *x509.Certificate {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(data)
	if block == nil {
		t.Fatalf("%s: no PEM block", path)
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

func TestBootstrapCreatesAPKIThatChainsTogether(t *testing.T) {
	dir := t.TempDir()
	p := testPaths(dir)
	created, err := Bootstrap(p, []string{"controller.example.com", "10.0.0.5", "localhost"})
	if err != nil {
		t.Fatal(err)
	}
	if len(created) != 6 {
		t.Fatalf("expected all six files to be created, got %v", created)
	}

	root := readCert(t, p.RootCert)
	roots := x509.NewCertPool()
	roots.AddCert(root)

	// the server certificate verifies against the root for its names and its IP
	server := readCert(t, p.ServerCert)
	for _, name := range []string{"controller.example.com", "localhost"} {
		if _, err := server.Verify(x509.VerifyOptions{Roots: roots, DNSName: name, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); err != nil {
			t.Errorf("server certificate does not verify for %s: %v", name, err)
		}
	}
	if err := server.VerifyHostname("10.0.0.5"); err != nil {
		t.Errorf("server certificate does not cover the IP address: %v", err)
	}

	// a device client certificate signed by the loaded sub-CA verifies through sub-CA to root
	sub, err := LoadCA(p.SubCert, p.SubKey)
	if err != nil {
		t.Fatalf("the sub-CA must be loadable by the service: %v", err)
	}
	clientPEM, _, err := sub.SignClientCert("device-1")
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode([]byte(clientPEM))
	client, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	inter := x509.NewCertPool()
	inter.AddCert(sub.Cert)
	if _, err := client.Verify(x509.VerifyOptions{Roots: roots, Intermediates: inter, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		t.Errorf("a device certificate does not chain to the root: %v", err)
	}

	// the server certificate must not be usable as a client certificate, nor sign anything
	if _, err := server.Verify(x509.VerifyOptions{Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err == nil {
		t.Errorf("the server certificate must not verify for client authentication")
	}
	if server.IsCA {
		t.Errorf("the server certificate must not be a CA")
	}

	for _, key := range []string{p.RootKey, p.SubKey, p.ServerKey} {
		if st, err := os.Stat(key); err != nil || st.Mode().Perm() != 0o600 {
			t.Errorf("%s must be mode 600, got %v (err %v)", key, st.Mode().Perm(), err)
		}
	}
}

func TestBootstrapIsIdempotent(t *testing.T) {
	dir := t.TempDir()
	p := testPaths(dir)
	if _, err := Bootstrap(p, []string{"a.example"}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(p.RootCert)
	created, err := Bootstrap(p, []string{"other.example"})
	if err != nil || len(created) != 0 {
		t.Fatalf("a second run must do nothing, got %v (err %v)", created, err)
	}
	if after, _ := os.ReadFile(p.RootCert); string(after) != string(before) {
		t.Errorf("an existing root CA must never be replaced")
	}
}

func TestBootstrapReissuesOnlyAMissingServerCertificate(t *testing.T) {
	dir := t.TempDir()
	p := testPaths(dir)
	if _, err := Bootstrap(p, []string{"old.example"}); err != nil {
		t.Fatal(err)
	}
	root := readCert(t, p.RootCert)
	os.Remove(p.ServerCert)
	os.Remove(p.ServerKey)

	created, err := Bootstrap(p, []string{"new.example"})
	if err != nil || len(created) != 2 {
		t.Fatalf("expected only the server certificate and key, got %v (err %v)", created, err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(root)
	if _, err := readCert(t, p.ServerCert).Verify(x509.VerifyOptions{Roots: roots, DNSName: "new.example"}); err != nil {
		t.Errorf("the re-issued server certificate must chain to the same root: %v", err)
	}
}

func TestBootstrapAcceptsAnExternalPKIWithoutTheRootKey(t *testing.T) {
	dir := t.TempDir()
	p := testPaths(dir)
	if _, err := Bootstrap(p, []string{"a.example"}); err != nil {
		t.Fatal(err)
	}
	// what an external PKI hands over: no root CA key
	os.Remove(p.RootKey)
	created, err := Bootstrap(p, []string{"a.example"})
	if err != nil || len(created) != 0 {
		t.Fatalf("a complete PKI without the root key must be left alone, got %v (err %v)", created, err)
	}
	// but if something has to be issued, the missing root key is a clear error
	os.Remove(p.ServerCert)
	os.Remove(p.ServerKey)
	if _, err := Bootstrap(p, []string{"a.example"}); err == nil {
		t.Errorf("issuing without the root CA key must fail")
	}
}

func TestBootstrapRefusesInconsistentStates(t *testing.T) {
	// half a pair
	dir := t.TempDir()
	p := testPaths(dir)
	if _, err := Bootstrap(p, []string{"a.example"}); err != nil {
		t.Fatal(err)
	}
	os.Remove(p.SubKey)
	if _, err := Bootstrap(p, []string{"a.example"}); err == nil {
		t.Errorf("a sub-CA certificate without its key must be refused")
	}

	// root gone, rest still there: a new root would not match
	dir2 := t.TempDir()
	p2 := testPaths(dir2)
	if _, err := Bootstrap(p2, []string{"a.example"}); err != nil {
		t.Fatal(err)
	}
	os.Remove(p2.RootCert)
	os.Remove(p2.RootKey)
	if _, err := Bootstrap(p2, []string{"a.example"}); err == nil {
		t.Errorf("a missing root CA next to an existing sub-CA must be refused")
	}

	// no host at all
	if _, err := Bootstrap(testPaths(t.TempDir()), nil); err == nil {
		t.Errorf("a server certificate without any host name must be refused")
	}
}
