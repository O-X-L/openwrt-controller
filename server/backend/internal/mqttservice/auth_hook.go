package mqttservice

import (
	"log/slog"
	"strings"
	"time"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/packets"

	"controller/internal/config"
	"controller/internal/db"
	"controller/internal/util"
)

// clientRemoteAddr returns cl's connecting IP for logging, port stripped
// (see util.HostOnly's doc comment).
func clientRemoteAddr(cl *mqtt.Client) string {
	return util.HostOnly(cl.Net.Remote)
}

// deviceAuthHook authenticates and ACL-scopes devices directly against the
// devices table - this is what closes the long-standing gap where device
// connect_id/connect_key pairs were generated and hashed into Postgres at
// onboarding but never provisioned into any broker-side auth store: with
// the broker embedded in this process, there is no separate auth store to
// provision - the devices table already is it.
type deviceAuthHook struct {
	mqtt.HookBase
	store *db.DataStore
}

func newDeviceAuthHook(store *db.DataStore) *deviceAuthHook {
	return &deviceAuthHook{store: store}
}

func (h *deviceAuthHook) ID() string {
	return "device-auth"
}

func (h *deviceAuthHook) Provides(b byte) bool {
	return b == mqtt.OnConnectAuthenticate || b == mqtt.OnACLCheck || b == mqtt.OnDisconnect
}

// OnConnectAuthenticate validates the device's MQTT username/password
// (connect_id/connect_key) against the connect_key_hash stored at
// onboarding. Client-certificate verification itself already happened at
// the TLS layer (ClientAuth: tls.RequireAndVerifyClientCert) before this
// is ever called - this only binds the connection to a specific device
// identity. Every branch logs its own remote address (clientRemoteAddr) - a
// rejected app-layer connect attempt (bad/unknown connect_id/connect_key)
// is exactly the kind of thing worth tracing back to a source IP.
//
// Also rejects any CONNECT that sets WillFlag: a client's Last-Will-and-
// Testament topic/payload is taken verbatim from the CONNECT packet and,
// unlike a normal PUBLISH, is delivered by mochi-mqtt's sendLWT via
// publishToSubscribers with no OnACLCheck call anywhere in that path - so
// without this rejection, any device could set its Will topic to another
// device's rx/task (or rx/config) and simply disconnect uncleanly (no
// DISCONNECT packet - a dropped connection, a crash, or a duplicate-Client-
// ID takeover all qualify) to have the broker deliver an arbitrary payload
// straight to that other device's handle_generic_task/handle_config_update,
// bypassing the "own topic namespace only" restriction entirely. The real
// controller-agent.lua never sets a Will, so this has no legitimate-traffic
// impact.
func (h *deviceAuthHook) OnConnectAuthenticate(cl *mqtt.Client, pk packets.Packet) bool {
	connectID := string(pk.Connect.Username)
	connectKey := string(pk.Connect.Password)
	if connectID == "" || connectKey == "" {
		slog.Warn("mqtt connect rejected: missing connect_id/connect_key", "ip", clientRemoteAddr(cl))
		return false
	}
	if pk.Connect.WillFlag {
		slog.Warn("mqtt connect rejected: LWT (Will) is not permitted for device connections", "ip", clientRemoteAddr(cl), "connect_id", connectID)
		return false
	}

	hash, err := h.store.Device.GetDeviceConnectKeyHash(connectID)
	if err != nil {
		slog.Warn("mqtt connect rejected: unknown connect_id", "ip", clientRemoteAddr(cl), "connect_id", connectID)
		return false
	}

	ok, err := util.Argon2CompareSecret(connectKey, hash)
	if err != nil {
		slog.Error("mqtt connect rejected: connect_key comparison failed", "ip", clientRemoteAddr(cl), "connect_id", connectID, "error", err)
		return false
	}
	if !ok {
		slog.Warn("mqtt connect rejected: wrong connect_key", "ip", clientRemoteAddr(cl), "connect_id", connectID)
		return false
	}

	// Roadmap.md's B11: this is the primary, event-driven online signal - a
	// real MQTT connect that just passed authentication. Runs after every
	// check above has already succeeded, so a rejected connect attempt
	// never flips a device online. See SetDeviceOnline's own doc comment
	// for why this write is safe even for a session-takeover reconnect
	// (idempotent no-op if already online) and OnDisconnect below for why
	// the takeover's own old-connection disconnect must NOT write offline
	// after this.
	if err := h.store.Device.SetDeviceOnline(connectID, time.Now()); err != nil {
		slog.Error("mqttservice: failed to record device online", "connect_id", connectID, "error", err)
	}

	slog.Info("mqtt device authenticated", "ip", clientRemoteAddr(cl), "connect_id", connectID)
	return true
}

// OnACLCheck restricts a device to its own topic namespace
// (pattern read openwrt/%u/rx/#, pattern write openwrt/%u/tx/#).
// The backend's own publish/subscribe calls (internal/mqttservice/broker.go's EmbeddedBroker)
// go through mochi-mqtt's InlineClient path instead of a
// real client connection and bypass this check entirely, so no
// broker-wide-privileged user is needed anymore.
func (h *deviceAuthHook) OnACLCheck(cl *mqtt.Client, topic string, write bool) bool {
	connectID := string(cl.Properties.Username)
	if connectID == "" {
		return false
	}

	var allowed bool
	if write {
		allowed = strings.HasPrefix(topic, config.MQTT_TOPIC_PREFIX+connectID+"/tx/")
	} else {
		allowed = strings.HasPrefix(topic, config.MQTT_TOPIC_PREFIX+connectID+"/rx/")
	}
	// A legitimate device only ever touches its own namespace, so a denial
	// here is a real signal (a bug, or a device trying to reach outside its
	// scope) - worth the remote address, unlike the read/write calls the
	// ACL actually lets through.
	if !allowed {
		slog.Warn("mqtt publish/subscribe denied by ACL", "ip", clientRemoteAddr(cl), "connect_id", connectID, "topic", topic, "write", write)
	}
	return allowed
}

// OnDisconnect logs whenever a device connection is dropped because a
// second connection took over its Client ID - the MQTT-level
// duplicate-onboarding protection Design.md relies on (a mistakenly
// duplicated onboarding command causes a visible reconnect-thrashing
// loop). Kept visible in logs rather than silent, since this project
// deliberately doesn't reimplement per-cert-CN connection limit
// (p.e. via haproxy) on top of it.
//
// Also records the device offline (Roadmap.md's B11) for every disconnect
// *except* a session-takeover: mochi-mqtt calls the new connection's
// OnConnectAuthenticate (which already recorded it online) strictly before
// triggering the old connection's disconnect
// (Server.EstablishConnection -> inheritClientSession, confirmed against
// the mochi-mqtt v2.7.9 source), but the old connection's own OnDisconnect
// still fires asynchronously in its own goroutine sometime after that - so
// writing offline here unconditionally would race the new connection's
// online write and could easily flip a device that's actually fine back to
// offline right after it reconnected. Skipping it is also correct
// semantically: a session-takeover means a new connection immediately
// replaced the old one, so the device was never actually without a live
// connection from the fleet's perspective.
//
// Takeover detection deliberately uses cl.IsTakenOver(), not
// errors.Is(err, packets.ErrSessionTakenOver) - confirmed against the
// mochi-mqtt v2.7.9 source (server.go's EstablishConnection) and against a
// real end-to-end takeover
// (test/integration's TestEndToEndSessionTakeoverNeverFlipsDeviceOffline,
// which caught this the first time round) that err here is actually the
// *evicted* client's own cl.Read() error - a low-level "use of closed
// network connection" from its socket being closed out from under it, not
// the ErrSessionTakenOver reason - because inheritClientSession's
// DisconnectClient calls cl.Stop(packets.ErrSessionTakenOver) on the
// *other* goroutine, and Client.Stop's sync.Once means that first Stop
// call is the one that sticks (visible via cl.StopCause()), while this
// goroutine's own later cl.Stop(err) call - with its own cl.Read() error -
// is the no-op second one; server.go then passes *that* local err, not
// StopCause(), to OnDisconnect. cl.IsTakenOver() reads the same
// isTakenOver flag inheritClientSession sets directly, independent of
// whichever error string happened to come back from the socket.
func (h *deviceAuthHook) OnDisconnect(cl *mqtt.Client, err error, _ bool) {
	if cl.IsTakenOver() {
		slog.Warn("mqttservice: device connection taken over by a new connection (duplicate onboarding/reconnect?)", "ip", clientRemoteAddr(cl), "client_id", cl.ID)
		return
	}

	connectID := string(cl.Properties.Username)
	if connectID == "" {
		// Never got far enough through OnConnectAuthenticate to be bound to
		// a device identity - nothing to record.
		return
	}
	if err := h.store.Device.SetDeviceOffline(connectID, time.Now()); err != nil {
		slog.Error("mqttservice: failed to record device offline", "connect_id", connectID, "error", err)
	}
}
