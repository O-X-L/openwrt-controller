package mqttservice

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log/slog"
	"os"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/util"
)

// verifyNotRevoked returns a VerifyPeerCertificate callback that rejects a
// revoked device cert (see types.RevokedCertificate), identified by its
// CommonName - the device's connect_id (Design.md "Device Identity"). TLS-
// level on purpose, not an mqtt.Hook: it runs during the handshake, so a
// revoked device is torn down before mochi-mqtt reads a CONNECT packet. An
// untrusted cert never reaches it (normal verification aborts first).
//
// clientIP (supplied by buildListenerTLSConfig's GetConfigForClient, since
// this callback's signature has no connection ref) is logged with every
// rejection - a reconnect on a revoked cert is worth tracing to a source IP.
func verifyNotRevoked(store *db.DataStore, clientIP string) func(rawCerts [][]byte, verifiedChains [][]*x509.Certificate) error {
	return func(_ [][]byte, verifiedChains [][]*x509.Certificate) error {
		if len(verifiedChains) == 0 || len(verifiedChains[0]) == 0 {
			slog.Warn("mqtt tls handshake rejected: no verified client-certificate chain", "ip", clientIP)
			return fmt.Errorf("mqttservice: no verified client-certificate chain presented")
		}
		connectID := verifiedChains[0][0].Subject.CommonName

		revoked, err := store.Device.IsCertRevoked(connectID)
		if err != nil {
			slog.Error("mqtt tls handshake rejected: revocation check failed", "ip", clientIP, "connect_id", connectID, "error", err)
			return fmt.Errorf("mqttservice: revocation check failed for %q: %w", connectID, err)
		}
		if revoked {
			slog.Warn("mqtt tls handshake rejected: certificate revoked", "ip", clientIP, "connect_id", connectID)
			return fmt.Errorf("mqttservice: client-certificate for %q has been revoked", connectID)
		}
		return nil
	}
}

// Broker is the minimal MQTT surface the service needs - kept as an
// interface so tests can substitute a fake instead of a real broker.
type Broker interface {
	Subscribe(topic string, handler func(topic string, payload []byte)) error
	Publish(topic string, payload []byte) error
	Disconnect()
	// IsDeviceConnected reports whether connectID currently holds a live
	// connection - see EmbeddedBroker.IsDeviceConnected's doc comment.
	IsDeviceConnected(connectID string) bool
}

// EmbeddedBroker wraps an in-process mochi-mqtt broker that terminates the
// device-facing mTLS listener directly and authenticates/ACLs devices via
// deviceAuthHook against the devices table - no separate credential store.
type EmbeddedBroker struct {
	server *mqtt.Server
}

// NewEmbeddedBroker builds and starts the embedded broker (one TLS+mTLS
// listener plus the auth/ACL hook). store backs the hook's Postgres checks.
func NewEmbeddedBroker(store *db.DataStore) (*EmbeddedBroker, error) {
	tlsConfig, err := buildListenerTLSConfig(store)
	if err != nil {
		return nil, err
	}

	// slog.Default() unifies the broker's internal logging with this
	// process's handler (cmd/controller/main.go) - one format, not mochi's
	// hardcoded text handler a log pipeline would have to parse two ways.
	server := mqtt.New(&mqtt.Options{InlineClient: true, Logger: slog.Default()})

	if err = server.AddHook(newDeviceAuthHook(store), nil); err != nil {
		return nil, fmt.Errorf("mqttservice: failed to add auth hook: %w", err)
	}

	tcp := listeners.NewTCP(listeners.Config{
		ID:        "mqtt",
		Address:   config.GetMQTTListener(),
		TLSConfig: tlsConfig,
	})
	if err = server.AddListener(tcp); err != nil {
		return nil, fmt.Errorf("mqttservice: failed to add listener: %w", err)
	}

	if err = server.Serve(); err != nil {
		return nil, fmt.Errorf("mqttservice: failed to start broker: %w", err)
	}

	return &EmbeddedBroker{server: server}, nil
}

// buildListenerTLSConfig loads the broker's server cert/key and the sub-CA
// used to verify device client certs; store backs the revocation check.
func buildListenerTLSConfig(store *db.DataStore) (*tls.Config, error) {
	cert, err := tls.LoadX509KeyPair(config.GetTLSCert(), config.GetTLSKey())
	if err != nil {
		return nil, fmt.Errorf("mqttservice: failed to load broker TLS cert/key: %w", err)
	}

	clientCAPEM, err := os.ReadFile(config.GetCACertPath())
	if err != nil {
		return nil, fmt.Errorf("mqttservice: failed to read client CA cert: %w", err)
	}
	clientCAs := x509.NewCertPool()
	if !clientCAs.AppendCertsFromPEM(clientCAPEM) {
		return nil, fmt.Errorf("mqttservice: failed to parse client CA cert %s", config.GetCACertPath())
	}

	tlsConfig := &tls.Config{
		Certificates: []tls.Certificate{cert},
		ClientCAs:    clientCAs,
		ClientAuth:   tls.RequireAndVerifyClientCert,
	}

	// GetConfigForClient is the only place that exposes the raw net.Conn
	// (ClientHelloInfo.Conn); VerifyPeerCertificate has no connection ref,
	// so this is the only way to log the remote address on revocation.
	tlsConfig.GetConfigForClient = func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
		clientIP := ""
		if hello.Conn != nil {
			clientIP = util.HostOnly(hello.Conn.RemoteAddr().String())
		}
		perConn := tlsConfig.Clone()
		perConn.GetConfigForClient = nil // this connection's handshake already has its config; avoid any recursion
		perConn.VerifyPeerCertificate = verifyNotRevoked(store, clientIP)
		return perConn, nil
	}

	return tlsConfig, nil
}

// Subscribe registers an inline subscription; the backend is never a real
// MQTT client, so this bypasses OnACLCheck (see mochi's InlineClient docs).
func (b *EmbeddedBroker) Subscribe(topic string, handler func(topic string, payload []byte)) error {
	return b.server.Subscribe(topic, 0, func(_ *mqtt.Client, _ packets.Subscription, pk packets.Packet) {
		handler(pk.TopicName, pk.Payload)
	})
}

func (b *EmbeddedBroker) Publish(topic string, payload []byte) error {
	return b.server.Publish(topic, payload, false, 0)
}

func (b *EmbeddedBroker) Disconnect() {
	_ = b.server.Close()
}

// IsDeviceConnected reports whether connectID holds a live connection,
// checked against mochi-mqtt's client registry (Client ID == connect_id,
// see Design.md "Device Identity"). internal/scheduler uses it to skip
// tasks for absent devices: publishes are fire-and-forget (QoS 0, no
// retained queuing - Roadmap.md E17), so a task to an offline device would
// otherwise sit "queued" in the WebUI forever.
func (b *EmbeddedBroker) IsDeviceConnected(connectID string) bool {
	_, ok := b.server.Clients.Get(connectID)
	return ok
}
