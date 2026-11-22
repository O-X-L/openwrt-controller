package mqttservice

import (
	"errors"
	"testing"
	"time"

	mqtt "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/packets"

	"controller/internal/db"
	"controller/internal/util"
)

func connectPacket(username, password string) packets.Packet {
	return packets.Packet{Connect: packets.ConnectParams{
		Username: []byte(username),
		Password: []byte(password),
	}}
}

func connectPacketWithWill(username, password, willTopic string) packets.Packet {
	pk := connectPacket(username, password)
	pk.Connect.WillFlag = true
	pk.Connect.WillTopic = willTopic
	return pk
}

func TestOnConnectAuthenticateAcceptsMatchingKey(t *testing.T) {
	hash, err := util.Argon2HashSecret("s3cr3t")
	if err != nil {
		t.Fatalf("failed to hash test secret: %v", err)
	}
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		GetDeviceConnectKeyHashFunc: func(connectID string) (string, error) {
			if connectID != "dev1" {
				t.Fatalf("unexpected connectID: %s", connectID)
			}
			return hash, nil
		},
	}}
	hook := newDeviceAuthHook(store)

	if ok := hook.OnConnectAuthenticate(&mqtt.Client{}, connectPacket("dev1", "s3cr3t")); !ok {
		t.Error("expected matching connect_id/connect_key to be accepted")
	}
}

func TestOnConnectAuthenticateRejectsWrongKey(t *testing.T) {
	hash, _ := util.Argon2HashSecret("s3cr3t")
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		GetDeviceConnectKeyHashFunc: func(connectID string) (string, error) { return hash, nil },
	}}
	hook := newDeviceAuthHook(store)

	if ok := hook.OnConnectAuthenticate(&mqtt.Client{}, connectPacket("dev1", "wrong")); ok {
		t.Error("expected mismatched connect_key to be rejected")
	}
}

func TestOnConnectAuthenticateRejectsUnknownDevice(t *testing.T) {
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		GetDeviceConnectKeyHashFunc: func(connectID string) (string, error) {
			return "", errors.New("not found")
		},
	}}
	hook := newDeviceAuthHook(store)

	if ok := hook.OnConnectAuthenticate(&mqtt.Client{}, connectPacket("ghost", "anything")); ok {
		t.Error("expected unknown connect_id to be rejected")
	}
}

func TestOnConnectAuthenticateRejectsEmptyCredentials(t *testing.T) {
	hook := newDeviceAuthHook(&db.DataStore{Device: &db.TestMockDeviceStore{}})

	if ok := hook.OnConnectAuthenticate(&mqtt.Client{}, connectPacket("", "")); ok {
		t.Error("expected empty username/password to be rejected")
	}
}

func TestOnConnectAuthenticateRejectsWillFlag(t *testing.T) {
	hash, err := util.Argon2HashSecret("s3cr3t")
	if err != nil {
		t.Fatalf("failed to hash test secret: %v", err)
	}
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		GetDeviceConnectKeyHashFunc: func(connectID string) (string, error) {
			return hash, nil
		},
	}}
	hook := newDeviceAuthHook(store)

	// Otherwise-valid credentials, but WillFlag is set - this is the
	// exact shape of a CONNECT packet that would otherwise let a device
	// plant an LWT pointing at another device's rx/task topic (see this
	// hook's doc comment).
	if ok := hook.OnConnectAuthenticate(&mqtt.Client{}, connectPacketWithWill("dev1", "s3cr3t", "openwrt/dev2/rx/task")); ok {
		t.Error("expected a CONNECT with WillFlag set to be rejected even with valid connect_id/connect_key")
	}
}

func clientAs(connectID string) *mqtt.Client {
	return &mqtt.Client{Properties: mqtt.ClientProperties{Username: []byte(connectID)}}
}

func TestOnACLCheckAllowsOwnTopics(t *testing.T) {
	hook := newDeviceAuthHook(&db.DataStore{})
	cl := clientAs("dev1")

	if ok := hook.OnACLCheck(cl, "openwrt/dev1/rx/task", false); !ok {
		t.Error("expected device to read its own rx topic")
	}
	if ok := hook.OnACLCheck(cl, "openwrt/dev1/tx/heartbeat", true); !ok {
		t.Error("expected device to write its own tx topic")
	}
}

func TestOnACLCheckDeniesCrossDeviceTopics(t *testing.T) {
	hook := newDeviceAuthHook(&db.DataStore{})
	cl := clientAs("dev1")

	if ok := hook.OnACLCheck(cl, "openwrt/dev2/rx/task", false); ok {
		t.Error("expected device to be denied another device's rx topic")
	}
	if ok := hook.OnACLCheck(cl, "openwrt/dev2/tx/heartbeat", true); ok {
		t.Error("expected device to be denied another device's tx topic")
	}
}

func TestOnACLCheckDeniesWrongDirection(t *testing.T) {
	hook := newDeviceAuthHook(&db.DataStore{})
	cl := clientAs("dev1")

	if ok := hook.OnACLCheck(cl, "openwrt/dev1/rx/task", true); ok {
		t.Error("expected device to be denied writing to its own rx topic")
	}
	if ok := hook.OnACLCheck(cl, "openwrt/dev1/tx/heartbeat", false); ok {
		t.Error("expected device to be denied reading its own tx topic")
	}
}

func TestOnConnectAuthenticateSuccessRecordsDeviceOnline(t *testing.T) {
	hash, err := util.Argon2HashSecret("s3cr3t")
	if err != nil {
		t.Fatalf("failed to hash test secret: %v", err)
	}
	var gotConnectID string
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		GetDeviceConnectKeyHashFunc: func(connectID string) (string, error) { return hash, nil },
		SetDeviceOnlineFunc: func(connectID string, at time.Time) error {
			gotConnectID = connectID
			return nil
		},
	}}
	hook := newDeviceAuthHook(store)

	if ok := hook.OnConnectAuthenticate(&mqtt.Client{}, connectPacket("dev1", "s3cr3t")); !ok {
		t.Fatal("expected matching connect_id/connect_key to be accepted")
	}
	if gotConnectID != "dev1" {
		t.Errorf("expected SetDeviceOnline to be called with connect_id dev1, got %q", gotConnectID)
	}
}

func TestOnConnectAuthenticateRejectedNeverRecordsOnline(t *testing.T) {
	called := false
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		GetDeviceConnectKeyHashFunc: func(connectID string) (string, error) { return "", errors.New("not found") },
		SetDeviceOnlineFunc: func(connectID string, at time.Time) error {
			called = true
			return nil
		},
	}}
	hook := newDeviceAuthHook(store)

	if ok := hook.OnConnectAuthenticate(&mqtt.Client{}, connectPacket("ghost", "anything")); ok {
		t.Fatal("expected unknown connect_id to be rejected")
	}
	if called {
		t.Error("expected a rejected connect attempt to never record the device online")
	}
}

func TestOnDisconnectRecordsDeviceOffline(t *testing.T) {
	var gotConnectID string
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		SetDeviceOfflineFunc: func(connectID string, wentOfflineAt time.Time) error {
			gotConnectID = connectID
			return nil
		},
	}}
	hook := newDeviceAuthHook(store)

	hook.OnDisconnect(clientAs("dev1"), nil, false)

	if gotConnectID != "dev1" {
		t.Errorf("expected SetDeviceOffline to be called with connect_id dev1, got %q", gotConnectID)
	}
}

// The session-takeover skip branch (cl.IsTakenOver()) has no unit-level
// test here: mqtt.Client's isTakenOver flag is set by mochi-mqtt's own
// server.go (inheritClientSession) and has no exported setter, so a
// package-external test like this one can't construct a *mqtt.Client that
// reports IsTakenOver() true - unlike the err parameter this branch used
// to (incorrectly) key off, which a plain struct literal could fake. See
// this method's own doc comment for why err itself can't be trusted here.
// The real proof this branch works is
// test/integration's TestEndToEndSessionTakeoverNeverFlipsDeviceOffline,
// which drives an actual mochi-mqtt session takeover end-to-end.

func TestOnDisconnectWithoutBoundIdentityIsNoOp(t *testing.T) {
	called := false
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		SetDeviceOfflineFunc: func(connectID string, wentOfflineAt time.Time) error {
			called = true
			return nil
		},
	}}
	hook := newDeviceAuthHook(store)

	// A connection that never made it through OnConnectAuthenticate has no
	// Properties.Username bound - nothing to record.
	hook.OnDisconnect(&mqtt.Client{}, nil, false)

	if called {
		t.Error("expected a disconnect with no bound connect_id to never record the device offline")
	}
}

func TestProvidesOnlyDeclaresHandledHooks(t *testing.T) {
	hook := newDeviceAuthHook(&db.DataStore{})

	for _, b := range []byte{mqtt.OnConnectAuthenticate, mqtt.OnACLCheck, mqtt.OnDisconnect} {
		if !hook.Provides(b) {
			t.Errorf("expected hook to provide byte %d", b)
		}
	}
	if hook.Provides(mqtt.OnPublish) {
		t.Error("expected hook not to provide unrelated hook points")
	}
}
