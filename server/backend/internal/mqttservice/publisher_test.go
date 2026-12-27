package mqttservice

import (
	"testing"

	"controller/internal/config"
)

func TestLocalPublisherPublishesGenericTaskToRXTopic(t *testing.T) {
	broker := &fakeBroker{}
	pub := NewLocalPublisher(broker)

	if err := pub.Publish("abc123", config.TASK_KIND_GENERIC, `{"id":"t1"}`); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(broker.published) != 1 {
		t.Fatalf("expected 1 publish, got %d", len(broker.published))
	}
	if broker.published[0].Topic != "openwrt/abc123/rx/task" {
		t.Errorf("unexpected topic: %s", broker.published[0].Topic)
	}
}

func TestLocalPublisherPublishesConfigToRXTopic(t *testing.T) {
	broker := &fakeBroker{}
	pub := NewLocalPublisher(broker)

	if err := pub.Publish("abc123", config.TASK_KIND_CONFIG, `{"id":"c1"}`); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if broker.published[0].Topic != "openwrt/abc123/rx/config" {
		t.Errorf("unexpected topic: %s", broker.published[0].Topic)
	}
}

func TestLocalPublisherPublishesPackageUpgradeToRXTaskTopic(t *testing.T) {
	broker := &fakeBroker{}
	pub := NewLocalPublisher(broker)

	if err := pub.Publish("abc123", config.TASK_KIND_PACKAGE_UPGRADE, `{"id":"p1"}`); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(broker.published) != 1 {
		t.Fatalf("expected 1 publish, got %d", len(broker.published))
	}
	if broker.published[0].Topic != "openwrt/abc123/rx/task" {
		t.Errorf("package_upgrade must ride the rx/task topic like generic, got %s", broker.published[0].Topic)
	}
}

func TestLocalPublisherRejectsUnknownKind(t *testing.T) {
	broker := &fakeBroker{}
	pub := NewLocalPublisher(broker)

	if err := pub.Publish("abc123", "bogus", `{}`); err == nil {
		t.Fatal("expected an error for an unknown task kind")
	}
	if len(broker.published) != 0 {
		t.Errorf("expected no publish to happen for an unknown kind")
	}
}

func TestLocalPublisherIsDeviceConnectedDelegatesToBroker(t *testing.T) {
	broker := &fakeBroker{connected: map[string]bool{"online-device": true}}
	pub := NewLocalPublisher(broker)

	if !pub.IsDeviceConnected("online-device") {
		t.Error("expected true for a connected device")
	}
	if pub.IsDeviceConnected("offline-device") {
		t.Error("expected false for a device absent from the broker's connected set")
	}
}

func TestLocalPublisherPropagatesPublishFailure(t *testing.T) {
	broker := &fakeBroker{PublishFunc: func(topic string, payload []byte) error { return errStoreFailureForTest }}
	pub := NewLocalPublisher(broker)

	if err := pub.Publish("abc123", config.TASK_KIND_GENERIC, `{}`); err == nil {
		t.Fatal("expected the broker's publish failure to propagate")
	}
}
