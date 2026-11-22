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

// verifyNotRevoked builds a tls.Config.VerifyPeerCertificate callback that
// rejects a connecting device whose client-certificate was revoked (see
// db.DeviceStore.DeleteDevice / types.RevokedCertificate), identified by the
// cert's CommonName - always the device's connect_id, see Design.md's
// "Device Identity". This is deliberately a TLS-level check, not an
// mqtt.Hook: it runs as part of the handshake itself
// (tls.Config.ClientAuth is RequireAndVerifyClientCert, so normal chain
// verification runs first and populates verifiedChains; VerifyPeerCertificate
// is then consulted before the handshake completes), so a revoked device's
// connection is torn down before mochi-mqtt ever reads a CONNECT packet -
// never mind the separate, application-layer connect_id/connect_key check
// deviceAuthHook.OnConnectAuthenticate makes. An untrusted cert (not signed
// by ClientCAs) never reaches this callback at all - the handshake aborts
// during normal verification before this is considered.
//
// clientIP is logged alongside every rejection/error - a device trying to
// reconnect on a revoked cert is exactly the kind of thing worth tracing
// back to a source IP, and VerifyPeerCertificate's own signature carries no
// connection reference to derive one from (see buildListenerTLSConfig's
// GetConfigForClient, which is what supplies it here).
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

// EmbeddedBroker wraps an in-process github.com/mochi-mqtt/server/v2
// broker. The broker itself lives in this process: it terminates
// the device-facing mTLS listener directly
// (ClientAuth: tls.RequireAndVerifyClientCert, verified against the same
// sub-CA internal/pki signs device certs with) and authenticates/ACLs
// devices via deviceAuthHook against the devices table - there is no
// separate broker-side credential store to provision at all.
type EmbeddedBroker struct {
	server *mqtt.Server
}

// NewEmbeddedBroker builds and starts the embedded broker: a single
// TLS+mTLS TCP listener plus the device auth/ACL hook. store is used by
// the hook to validate connect_id/connect_key against Postgres.
func NewEmbeddedBroker(store *db.DataStore) (*EmbeddedBroker, error) {
	tlsConfig, err := buildListenerTLSConfig(store)
	if err != nil {
		return nil, err
	}

	// Logger: slog.Default() - unifies the broker's own internal logging
	// (listener attach/start/stop, per-connection read errors, ...) with
	// this process's chosen slog handler (see cmd/controller/main.go),
	// instead of mochi's own hardcoded text handler - one log format across
	// the whole process, not a mix a downstream log pipeline has to parse
	// two ways.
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

// buildListenerTLSConfig loads the broker's own server cert/key and
// the sub-CA used to verify device client certs (the same file internal/pki signs those certs with).
// store backs VerifyPeerCertificate's revocation check (see verifyNotRevoked).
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

	// GetConfigForClient runs once per incoming connection, before the
	// handshake proper, and is handed the raw net.Conn (via
	// tls.ClientHelloInfo.Conn) - the only place in this API that exposes
	// one. VerifyPeerCertificate itself carries no connection reference at
	// all, so this is the only way to learn (and log) a connecting
	// device's remote address against a revocation rejection.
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

// Subscribe registers an in-process ("inline") subscription - the backend
// itself is never a real MQTT client, so this bypasses OnACLCheck
// entirely (see mochi-mqtt's InlineClient docs), same as the old static
// "controller" broker-user did by being broker-wide privileged.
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

// IsDeviceConnected reports whether a device with the given connect_id
// currently holds a live connection to the broker, checked directly
// against mochi-mqtt's own client registry (server.Clients) - the same
// Client ID a device's own MQTT session uses (controller-agent.lua sets
// client_id = connect_id, see Design.md's "Device Identity"). Used by
// internal/scheduler to skip dispatching a monitoring-task to a device
// that isn't actually there to receive it: the broker publishes
// fire-and-forget (QoS 0, no retained queuing for an offline client -
// Roadmap.md's E17), so a task dispatched to a disconnected device would
// otherwise just sit "queued" in the WebUI forever with nothing to show
// for it.
func (b *EmbeddedBroker) IsDeviceConnected(connectID string) bool {
	_, ok := b.server.Clients.Get(connectID)
	return ok
}
