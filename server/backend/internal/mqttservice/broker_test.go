package mqttservice

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"testing"
	"time"

	mqtt "github.com/mochi-mqtt/server/v2"

	"controller/internal/db"
)

// selfSignedLeaf builds a throwaway cert with the given CommonName - only
// Subject.CommonName is ever read by verifyNotRevoked, so it doesn't need
// to actually chain to anything.
func selfSignedLeaf(t *testing.T, commonName string) *x509.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("failed to generate key: %v", err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		t.Fatalf("failed to generate serial: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: commonName},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("failed to create cert: %v", err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("failed to parse cert: %v", err)
	}
	return cert
}

// TestEmbeddedBrokerIsDeviceConnected exercises IsDeviceConnected against a
// real (but unstarted/listener-less) mqtt.Server, registering/removing a
// client directly in its own Clients registry the same way a real
// connect/disconnect would - net.Pipe() stands in for a real TCP
// connection since server.NewClient only needs something satisfying
// net.Conn, never actual bytes on the wire for this.
func TestEmbeddedBrokerIsDeviceConnected(t *testing.T) {
	server := mqtt.New(nil)
	broker := &EmbeddedBroker{server: server}

	if broker.IsDeviceConnected("device-1") {
		t.Error("expected false before any client has connected")
	}

	clientConn, _ := net.Pipe()
	cl := server.NewClient(clientConn, "test-listener", "device-1", false)
	server.Clients.Add(cl)

	if !broker.IsDeviceConnected("device-1") {
		t.Error("expected true once the client is registered as connected")
	}
	if broker.IsDeviceConnected("device-2") {
		t.Error("expected false for a different connect_id that never connected")
	}

	server.Clients.Delete("device-1")
	if broker.IsDeviceConnected("device-1") {
		t.Error("expected false once the client is removed (disconnected)")
	}
}

func TestVerifyNotRevokedAcceptsUnrevokedDevice(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		IsCertRevokedFunc: func(connectID string) (bool, error) {
			if connectID != "dev1" {
				t.Fatalf("unexpected connectID: %s", connectID)
			}
			return false, nil
		},
	}}
	verify := verifyNotRevoked(store, "203.0.113.1:12345")

	chains := [][]*x509.Certificate{{selfSignedLeaf(t, "dev1")}}
	if err := verify(nil, chains); err != nil {
		t.Errorf("expected an unrevoked device to be accepted, got: %v", err)
	}
}

func TestVerifyNotRevokedRejectsRevokedDevice(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		IsCertRevokedFunc: func(connectID string) (bool, error) { return true, nil },
	}}
	verify := verifyNotRevoked(store, "203.0.113.1:12345")

	chains := [][]*x509.Certificate{{selfSignedLeaf(t, "revoked-dev")}}
	if err := verify(nil, chains); err == nil {
		t.Error("expected a revoked device's certificate to be rejected during the TLS handshake")
	}
}

func TestVerifyNotRevokedRejectsOnStoreError(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		IsCertRevokedFunc: func(connectID string) (bool, error) { return false, errors.New("db unavailable") },
	}}
	verify := verifyNotRevoked(store, "203.0.113.1:12345")

	chains := [][]*x509.Certificate{{selfSignedLeaf(t, "dev1")}}
	if err := verify(nil, chains); err == nil {
		t.Error("expected a revocation-check failure to fail closed (reject the connection)")
	}
}

func TestVerifyNotRevokedRejectsMissingVerifiedChain(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{}}
	verify := verifyNotRevoked(store, "203.0.113.1:12345")

	if err := verify(nil, nil); err == nil {
		t.Error("expected a missing verified chain to be rejected")
	}
}
