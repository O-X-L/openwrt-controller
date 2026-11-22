//go:build integration

package integration

// Live end-to-end coverage for deviceAuthHook.OnACLCheck itself. Unit-level
// coverage already exists (internal/mqttservice/auth_hook_test.go's
// TestOnACLCheckAllowsOwnTopics/DeniesCrossDeviceTopics/DeniesWrongDirection),
// but those call the hook function directly against a hand-built *mqtt.Client
// - never through a real connection or the actual broker's publish/subscribe
// dispatch. This proves the same guarantee holds over the real wire
// protocol: a device attempting to publish or subscribe to another device's
// topic over its own live MQTT connection is actually denied by the running
// broker, not just by the hook function in isolation.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	mqtt_client "github.com/eclipse/paho.mqtt.golang"

	"controller/internal/config"
	"controller/internal/types"
)

func TestEndToEndCrossDevicePublishAndSubscribeDeniedByACL(t *testing.T) {
	apiURL, mqttAddr, clientTLSConfig, _, _, _, cleanup := setupStack(t, "sqlite")
	defer cleanup()

	victimID, victimConnectID, victimConnectKey := createDevice(t, apiURL, "victim-router")
	_, attackerConnectID, attackerConnectKey := createDevice(t, apiURL, "attacker-router")

	victim := connectSimulatedAgent(t, mqttAddr, clientTLSConfig, victimConnectID, victimConnectKey)
	defer victim.disconnect()
	attacker := connectSimulatedAgent(t, mqttAddr, clientTLSConfig, attackerConnectID, attackerConnectKey)
	defer attacker.disconnect()

	victimTaskTopic := config.MQTT_TOPIC_PREFIX + victimConnectID + config.MQTT_TOPIC_RX_TASK
	victimReceived := make(chan []byte, 1)
	if token := victim.client.Subscribe(victimTaskTopic, 1, func(_ mqtt_client.Client, msg mqtt_client.Message) {
		victimReceived <- msg.Payload()
	}); !token.WaitTimeout(5*time.Second) || token.Error() != nil {
		t.Fatalf("victim failed to subscribe to its own rx/task topic: %v", token.Error())
	}
	time.Sleep(300 * time.Millisecond)

	// --- Cross-device PUBLISH: the attacker, over its own real, ordinary
	// MQTT connection, tries to write directly onto the victim's own
	// rx/task topic - no packet-crafting needed, this is exactly the
	// normal PUBLISH path OnACLCheck exists to guard (unlike the LWT
	// bypass covered by security_will_test.go). ---
	maliciousPayload, _ := json.Marshal(types.AgentTaskPayload{
		ID: "evil-2", Task: "id; whoami", Triggers: []string{"end"},
	})
	pubToken := attacker.client.Publish(victimTaskTopic, 1, false, maliciousPayload)
	pubToken.WaitTimeout(3 * time.Second)
	// mochi-mqtt treats a QoS 1 publish denied by OnACLCheck as a protocol
	// violation and drops the connection outright (logged as "error
	// processing packet" / "not authorized") rather than acking or
	// silently ignoring it - paho then auto-reconnects and retries, and
	// gets denied again each time. Either way the only real proof is that
	// the payload never actually arrives.

	select {
	case payload := <-victimReceived:
		t.Fatalf("ACL bypass: victim's own rx/task topic received a cross-device PUBLISH from another device: %s", payload)
	case <-time.After(2 * time.Second):
		// expected: nothing arrives
	}

	// --- Cross-device SUBSCRIBE: the attacker tries to read the victim's
	// own rx/task topic. Proving denial isn't just "nothing happened to be
	// published yet" - dispatch a real task to the victim afterwards via
	// the normal API and confirm the attacker's subscription never fires,
	// while the victim's own legitimate subscription still does (control:
	// proves the harness itself works, this isn't just a broken test). ---
	attackerReceived := make(chan []byte, 1)
	attacker.client.Subscribe(victimTaskTopic, 1, func(_ mqtt_client.Client, msg mqtt_client.Message) {
		attackerReceived <- msg.Payload()
	}).WaitTimeout(3 * time.Second)
	time.Sleep(300 * time.Millisecond)

	taskBody, _ := json.Marshal(types.GenericTaskRequest{Task: "echo hi", Triggers: []string{"end"}})
	resp, err := testHTTPClient.Post(fmt.Sprintf("%s/api/devices/%d/tasks", apiURL, victimID), "application/json", bytes.NewReader(taskBody))
	if err != nil {
		t.Fatalf("failed to dispatch a real task to the victim: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 dispatching the real task, got %d", resp.StatusCode)
	}

	select {
	case <-victimReceived:
		// expected: the victim's own legitimate subscription still works
	case <-time.After(5 * time.Second):
		t.Fatalf("victim never received the legitimately-dispatched task - test setup is broken")
	}
	select {
	case payload := <-attackerReceived:
		t.Fatalf("ACL bypass: attacker's cross-device SUBSCRIBE to the victim's rx/task topic received a message: %s", payload)
	default:
		// expected: the attacker's cross-device subscription never fires
	}
}
