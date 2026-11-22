//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	mqtt_client "github.com/eclipse/paho.mqtt.golang"

	"controller/internal/config"
	"controller/internal/types"
)

// respondToConfigUpdates answers every config update the way a healthy agent
// does after applying and verifying it: one "end" event, no rollback.
func (a *simulatedAgent) respondToConfigUpdates(connectID string) {
	topic := config.MQTT_TOPIC_PREFIX + connectID + config.MQTT_TOPIC_RX_CONFIG
	a.client.Subscribe(topic, 1, func(_ mqtt_client.Client, msg mqtt_client.Message) {
		var payload types.AgentConfigPayload
		if err := json.Unmarshal(msg.Payload(), &payload); err != nil {
			return
		}
		resp, _ := json.Marshal(map[string]any{"id": payload.ID, "event": "end"})
		a.client.Publish(config.MQTT_TOPIC_PREFIX+connectID+config.MQTT_TOPIC_TX_CONFIG_RESPONSE, 1, false, resp)
	})
}

func getDevice(t *testing.T, apiURL string, id int) types.Device {
	t.Helper()
	resp := apiRequest(t, http.MethodGet, fmt.Sprintf("%s/api/devices/%d", apiURL, id), nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 getting device %d, got %d", id, resp.StatusCode)
	}
	var d types.Device
	if err := json.NewDecoder(resp.Body).Decode(&d); err != nil {
		t.Fatalf("failed to decode device: %v", err)
	}
	return d
}

func waitForConfigStatus(t *testing.T, apiURL string, id int, want string) types.Device {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	var d types.Device
	for time.Now().Before(deadline) {
		d = getDevice(t, apiURL, id)
		if d.ConfigStatus == want {
			return d
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("device %d never reached config_status %q (last: %q)", id, want, d.ConfigStatus)
	return d
}

func applyConfig(t *testing.T, apiURL string, id int) {
	t.Helper()
	resp := apiRequest(t, http.MethodPost, fmt.Sprintf("%s/api/devices/%d/apply_config", apiURL, id), nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 applying config to device %d, got %d", id, resp.StatusCode)
	}
}

// TestEndToEndConfigStatusFollowsAppliedConfig walks the whole cycle against
// the real API, broker and DB: never applied (unknown) -> apply (the agent reports the
// update finished) -> up to date -> the effective config changes -> outdated
// -> apply again -> up to date. The point: the hash stored from the task's
// payload (JSON round trip included) really equals what is rendered again
// later, so "up to date" is not a coincidence.
func TestEndToEndConfigStatusFollowsAppliedConfig(t *testing.T) {
	for _, driver := range []string{"sqlite", "postgres"} {
		t.Run(driver, func(t *testing.T) {
			apiURL, mqttAddr, tlsConfig, _, store, _, cleanup := setupStack(t, driver)
			defer cleanup()

			deviceID, connectID, connectKey := createDevice(t, apiURL, "it-router-config-status")
			agent := connectSimulatedAgent(t, mqttAddr, tlsConfig, connectID, connectKey)
			defer agent.disconnect()
			agent.respondToConfigUpdates(connectID)
			time.Sleep(300 * time.Millisecond) // let the subscription settle

			d := getDevice(t, apiURL, deviceID)
			if d.ConfigStatus != "unmanaged" {
				t.Fatalf("a device without a linked model is unmanaged, got %q", d.ConfigStatus)
			}
			if err := store.Device.UpdateDeviceModel(deviceID, "OWRT-Controller Test AP (DSA, 1 NIC)"); err != nil {
				t.Fatalf("failed to link the model: %v", err)
			}
			// a config update now requires a reported MAC (it pins the management
			// interface's MAC); this agent only answers config updates, so set it
			// directly.
			if err := store.Device.UpdateDeviceMACAddress(connectID, "aa:bb:cc:dd:ee:01"); err != nil {
				t.Fatalf("failed to set the MAC: %v", err)
			}
			// nothing was applied yet, so there is no applied config to compare with
			if d = getDevice(t, apiURL, deviceID); d.ConfigStatus != "unknown" || d.LastConfigUpdateAt != nil {
				t.Fatalf("expected unknown without a timestamp for a device that was never applied, got %q / %v", d.ConfigStatus, d.LastConfigUpdateAt)
			}

			applyConfig(t, apiURL, deviceID)
			d = waitForConfigStatus(t, apiURL, deviceID, "up_to_date")
			if d.LastConfigUpdateAt == nil {
				t.Fatalf("a finished update must stamp the device")
			}
			firstStamp := *d.LastConfigUpdateAt

			// The effective config changes (a VLAN appears in the device's group).
			if _, err := store.NetworkSettings.UpsertNetworkSettings(d.GroupID,
				[]types.DeviceVLANSettings{{UID: "a1b2c3", VID: 10}}, nil); err != nil {
				t.Fatalf("failed to change the network settings: %v", err)
			}
			waitForConfigStatus(t, apiURL, deviceID, "outdated")

			// A device-specific static IP is part of the effective config too.
			applyConfig(t, apiURL, deviceID)
			waitForConfigStatus(t, apiURL, deviceID, "up_to_date")
			if _, err := store.StaticIPs.ReplaceStaticIPs(deviceID,
				[]types.DeviceStaticIP{{VLANUID: types.UntaggedVLANUID, Address: "192.168.1.5/24"}}); err != nil {
				t.Fatalf("failed to set a static IP: %v", err)
			}
			waitForConfigStatus(t, apiURL, deviceID, "outdated")

			applyConfig(t, apiURL, deviceID)
			d = waitForConfigStatus(t, apiURL, deviceID, "up_to_date")
			if !d.LastConfigUpdateAt.After(firstStamp) {
				t.Errorf("the timestamp must move with each successful update: %v then %v", firstStamp, d.LastConfigUpdateAt)
			}

			// Changing a VLAN's ID (same uid) changes the rendered config -
			// the bridge follows the VID - so the device is outdated, but its
			// static-IP and wifi references do not break.
			if _, err := store.NetworkSettings.UpsertNetworkSettings(d.GroupID,
				[]types.DeviceVLANSettings{{UID: "a1b2c3", VID: 30}}, nil); err != nil {
				t.Fatalf("failed to change the VID: %v", err)
			}
			waitForConfigStatus(t, apiURL, deviceID, "outdated")
		})
	}
}
