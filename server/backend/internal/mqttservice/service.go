package mqttservice

import (
	"log/slog"

	"controller/internal/config"
	"controller/internal/db"
)

// Service subscribes to every device's tx/* topics and persists what it
// sees. Publishing back to a device (the other direction) goes through
// Publisher/LocalPublisher instead - see publisher.go.
type Service struct {
	Broker    Broker
	DataStore *db.DataStore
}

func NewService(broker Broker, store *db.DataStore) *Service {
	return &Service{Broker: broker, DataStore: store}
}

// Subscribe wires up all three tx/* wildcard subscriptions. Handler errors
// are logged, not fatal - a single malformed/unexpected message from one
// device must never take the whole service down.
func (s *Service) Subscribe() error {
	subs := []struct {
		topic   string
		handler func(*db.DataStore, string, []byte) error
	}{
		{config.MQTT_SUB_HEARTBEAT, HandleHeartbeat},
		{config.MQTT_SUB_TASK_RESPONSE, HandleTaskResponse},
		{config.MQTT_SUB_CONFIG_RESPONSE, HandleConfigResponse},
		{config.MQTT_SUB_UPGRADE_RESPONSE, HandleUpgradeResponse},
	}

	for _, sub := range subs {
		handler := sub.handler
		if err := s.Broker.Subscribe(sub.topic, func(topic string, payload []byte) {
			if err := handler(s.DataStore, topic, payload); err != nil {
				slog.Error("mqttservice: failed to handle message", "topic", topic, "error", err)
			}
		}); err != nil {
			return err
		}
	}
	return nil
}
