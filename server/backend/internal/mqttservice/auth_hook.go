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
// devices table: with the broker embedded in-process there is no separate
// auth store to provision, the devices table already is it.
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

// OnConnectAuthenticate validates connect_id/connect_key against the hash
// stored at onboarding; client-certificate verification already happened at
// the TLS layer (ClientAuth: tls.RequireAndVerifyClientCert), so this only
// binds the connection to a device identity. Each branch logs the source IP
// - a rejected app-layer connect is worth tracing. Rejects any WillFlag:
// mochi-mqtt's sendLWT delivers the Will verbatim with no OnACLCheck, so a
// device could point its Will at another device's rx/task and disconnect
// uncleanly to inject an arbitrary payload - bypassing the "own namespace"
// ACL entirely. controller-agent.lua never sets a Will.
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

	// Roadmap.md B11: primary online signal. Runs only after auth passed, so
	// a rejected connect never flips a device online. Idempotent for
	// session-takeover reconnects (see SetDeviceOnline); OnDisconnect skips
	// the takeover's old-connection disconnect for the same reason.
	if err := h.store.Device.SetDeviceOnline(connectID, time.Now()); err != nil {
		slog.Error("mqttservice: failed to record device online", "connect_id", connectID, "error", err)
	}

	slog.Info("mqtt device authenticated", "ip", clientRemoteAddr(cl), "connect_id", connectID)
	return true
}

// OnACLCheck restricts a device to its own namespace (read openwrt/%u/rx/#,
// write openwrt/%u/tx/#). The backend's own pub/sub uses mochi-mqtt's
// InlineClient path and bypasses this check, so no privileged user is needed.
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
	// A denial here is a real signal (bug or out-of-scope device), so log
	// the remote address; allowed calls are not logged.
	if !allowed {
		slog.Warn("mqtt publish/subscribe denied by ACL", "ip", clientRemoteAddr(cl), "connect_id", connectID, "topic", topic, "write", write)
	}
	return allowed
}

// OnDisconnect logs session takeovers (the MQTT duplicate-onboarding
// protection Design.md relies on) and records the device offline
// (Roadmap.md B11) - except on takeover, where the new connection's
// OnConnectAuthenticate already ran online first and this async offline
// write would race it. Takeover is detected via cl.IsTakenOver(), not the
// err passed here: that err is the evicted client's own cl.Read() error
// (its socket closed out from under it), not packets.ErrSessionTakenOver,
// which never reaches this handler. Confirmed against the mochi-mqtt v2.7.9
// source and test/integration's
// TestEndToEndSessionTakeoverNeverFlipsDeviceOffline.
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
