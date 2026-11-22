package mqttservice

import (
	"testing"

	"controller/internal/config"
)

func TestConnectIDFromTopic(t *testing.T) {
	id, err := ConnectIDFromTopic("openwrt/abc123/tx/heartbeat", config.MQTT_TOPIC_TX_HEARTBEAT)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != "abc123" {
		t.Errorf("expected connect_id 'abc123', got %q", id)
	}
}

func TestConnectIDFromTopicRejectsWrongPrefix(t *testing.T) {
	if _, err := ConnectIDFromTopic("other/abc123/tx/heartbeat", config.MQTT_TOPIC_TX_HEARTBEAT); err != ErrUnrecognizedTopic {
		t.Fatalf("expected ErrUnrecognizedTopic, got %v", err)
	}
}

func TestConnectIDFromTopicRejectsWrongSuffix(t *testing.T) {
	if _, err := ConnectIDFromTopic("openwrt/abc123/tx/task_response", config.MQTT_TOPIC_TX_HEARTBEAT); err != ErrUnrecognizedTopic {
		t.Fatalf("expected ErrUnrecognizedTopic, got %v", err)
	}
}

func TestConnectIDFromTopicRejectsEmptyConnectID(t *testing.T) {
	// "openwrt/" + "" + "/tx/heartbeat" - the empty-connect_id topic has a
	// double slash, distinguishing it from a topic that merely lacks a
	// connect_id segment.
	topic := config.MQTT_TOPIC_PREFIX + config.MQTT_TOPIC_TX_HEARTBEAT
	if _, err := ConnectIDFromTopic(topic, config.MQTT_TOPIC_TX_HEARTBEAT); err != ErrUnrecognizedTopic {
		t.Fatalf("expected ErrUnrecognizedTopic, got %v", err)
	}
}
