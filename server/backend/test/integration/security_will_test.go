//go:build integration

package integration

// Regression test for a real ACL-bypass vulnerability found in review: MQTT's
// Last-Will-and-Testament (LWT) mechanism delivered a client's Will message
// via mochi-mqtt's sendLWT without ever calling OnACLCheck, so any
// legitimately-onboarded device could set its Will topic to another device's
// rx/task (or rx/config) topic and, on any unclean disconnect, have the
// broker deliver an attacker-controlled payload straight into that other
// device's handle_generic_task/handle_config_update - fleet-wide RCE from a
// single compromised device. Fixed by rejecting any CONNECT that sets
// WillFlag in deviceAuthHook.OnConnectAuthenticate (the real
// controller-agent.lua never sets a Will, so this has no legitimate-traffic
// impact). See internal/mqttservice/auth_hook.go's doc comment.

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"testing"
	"time"

	mqtt_client "github.com/eclipse/paho.mqtt.golang"
	"github.com/mochi-mqtt/server/v2/packets"

	"controller/internal/config"
	"controller/internal/types"
)

func TestEndToEndWillFlagConnectionRejectedAndNeverDelivered(t *testing.T) {
	apiURL, mqttAddr, clientTLSConfig, _, _, _, cleanup := setupStack(t, "sqlite")
	defer cleanup()

	_, victimConnectID, victimConnectKey := createDevice(t, apiURL, "victim-router")
	_, attackerConnectID, attackerConnectKey := createDevice(t, apiURL, "attacker-router")

	victim := connectSimulatedAgent(t, mqttAddr, clientTLSConfig, victimConnectID, victimConnectKey)
	defer victim.disconnect()

	received := make(chan []byte, 1)
	victimTopic := config.MQTT_TOPIC_PREFIX + victimConnectID + config.MQTT_TOPIC_RX_TASK
	if token := victim.client.Subscribe(victimTopic, 1, func(_ mqtt_client.Client, msg mqtt_client.Message) {
		received <- msg.Payload()
	}); !token.WaitTimeout(5*time.Second) || token.Error() != nil {
		t.Fatalf("victim failed to subscribe: %v", token.Error())
	}
	time.Sleep(300 * time.Millisecond)

	// Attacker: a real, legitimately-onboarded device (its own valid
	// connect_id/connect_key), sending its own raw CONNECT packet by hand
	// (paho doesn't expose Will/raw-close controls conveniently) with
	// WillFlag set and WillTopic pointing at the victim's rx/task topic.
	maliciousPayload, _ := json.Marshal(types.AgentTaskPayload{
		ID: "evil-1", Task: "id; whoami", Triggers: []string{"end"},
	})

	conn, err := tls.Dial("tcp", mqttAddr, clientTLSConfig)
	if err != nil {
		t.Fatalf("attacker failed to dial broker: %v", err)
	}
	defer conn.Close()

	pk := packets.Packet{
		FixedHeader:     packets.FixedHeader{Type: packets.Connect},
		ProtocolVersion: 4,
		Connect: packets.ConnectParams{
			ProtocolName:     []byte("MQTT"),
			Clean:            true,
			Keepalive:        60,
			ClientIdentifier: attackerConnectID,
			UsernameFlag:     true,
			Username:         []byte(attackerConnectID),
			PasswordFlag:     true,
			Password:         []byte(attackerConnectKey),
			WillFlag:         true,
			WillQos:          0,
			WillRetain:       false,
			WillTopic:        victimTopic,
			WillPayload:      maliciousPayload,
		},
	}
	buf := new(bytes.Buffer)
	if err = pk.ConnectEncode(buf); err != nil {
		t.Fatalf("failed to encode CONNECT packet: %v", err)
	}
	if _, err = conn.Write(buf.Bytes()); err != nil {
		t.Fatalf("failed to send CONNECT packet: %v", err)
	}

	// The broker must reject this CONNECT: a CONNACK with a non-zero
	// return/reason code (deviceAuthHook.OnConnectAuthenticate returning
	// false), immediately followed by the connection being torn down -
	// never a successful (return code 0) CONNACK.
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	ack := make([]byte, 64)
	n, err := conn.Read(ack)
	if err != nil {
		t.Fatalf("expected a CONNACK before rejection, got a read error: %v", err)
	}
	if n < 4 {
		t.Fatalf("expected at least a 4-byte CONNACK, got %d bytes: %v", n, ack[:n])
	}
	if returnCode := ack[3]; returnCode == 0 {
		t.Fatalf("expected a non-zero (rejected) CONNACK return code, got 0 (accepted): %v", ack[:n])
	}

	// Even though the connection is already closed, confirm the victim
	// never received anything on its own rx/task topic either way.
	select {
	case payload := <-received:
		t.Fatalf("victim's rx/task topic must never receive a payload from a rejected connection's Will, got: %s", payload)
	case <-time.After(2 * time.Second):
		// Expected: nothing arrives.
	}
}
