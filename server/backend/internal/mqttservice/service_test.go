package mqttservice

import (
	"testing"
	"time"

	"controller/internal/config"
	"controller/internal/db"
)

func TestServiceSubscribeRegistersAllThreeTopics(t *testing.T) {
	broker := &fakeBroker{}
	svc := NewService(broker, &db.DataStore{})

	if err := svc.Subscribe(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	for _, topic := range []string{config.MQTT_SUB_HEARTBEAT, config.MQTT_SUB_TASK_RESPONSE, config.MQTT_SUB_CONFIG_RESPONSE} {
		if _, ok := broker.subscriptions[topic]; !ok {
			t.Errorf("expected a subscription registered for %s", topic)
		}
	}
}

func TestServiceSubscribePropagatesBrokerError(t *testing.T) {
	broker := &fakeBroker{SubscribeErr: errStoreFailureForTest}
	svc := NewService(broker, &db.DataStore{})

	if err := svc.Subscribe(); err != errStoreFailureForTest {
		t.Fatalf("expected broker error to propagate, got %v", err)
	}
}

func TestServiceSubscribeHeartbeatHandlerUpdatesStore(t *testing.T) {
	broker := &fakeBroker{}
	updated := false
	store := &db.DataStore{Device: &db.TestMockDeviceStore{
		UpdateDeviceHeartbeatFunc: func(connectID string, uptime int64, memRaw string, at time.Time) error {
			updated = true
			return nil
		},
	}}
	svc := NewService(broker, store)

	if err := svc.Subscribe(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	handler := broker.subscriptions[config.MQTT_SUB_HEARTBEAT]
	handler("openwrt/abc123/tx/heartbeat", []byte(`{"type":"heartbeat","uptime":1,"mem":{}}`))

	if !updated {
		t.Errorf("expected the heartbeat handler to update the device store")
	}
}

func TestServiceSubscribeHandlerErrorDoesNotPanic(t *testing.T) {
	broker := &fakeBroker{}
	store := &db.DataStore{Device: &db.TestMockDeviceStore{}}
	svc := NewService(broker, store)

	if err := svc.Subscribe(); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	handler := broker.subscriptions[config.MQTT_SUB_HEARTBEAT]
	// Malformed payload -> handler returns an error internally, which must
	// only be logged, never panic or propagate to the broker callback.
	handler("openwrt/abc123/tx/heartbeat", []byte(`not-json`))
}
