package mqttservice

import (
	"errors"

	"controller/internal/config"
)

var errUnknownTaskKind = errors.New("unknown task kind")

// Publisher delivers task/config payloads to a device's rx topic - the
// interface internal/apiserver depends on, split from Broker since callers
// only need per-device publish.
type Publisher interface {
	Publish(connectID, kind, payloadJSON string) error
	// IsDeviceConnected reports whether connectID holds a live connection;
	// internal/scheduler uses it to skip tasks for absent devices (see
	// EmbeddedBroker.IsDeviceConnected).
	IsDeviceConnected(connectID string) bool
}

// LocalPublisher implements Publisher by publishing in-process against the
// embedded broker - the replacement for the HTTP hop to a separate
// mqtt-service process this project once used.
type LocalPublisher struct {
	Broker Broker
}

func NewLocalPublisher(broker Broker) *LocalPublisher {
	return &LocalPublisher{Broker: broker}
}

func (p *LocalPublisher) Publish(connectID, kind, payloadJSON string) error {
	topic, err := rxTopicForKind(connectID, kind)
	if err != nil {
		return err
	}
	return p.Broker.Publish(topic, []byte(payloadJSON))
}

func (p *LocalPublisher) IsDeviceConnected(connectID string) bool {
	return p.Broker.IsDeviceConnected(connectID)
}

func rxTopicForKind(connectID, kind string) (string, error) {
	switch kind {
	case config.TASK_KIND_GENERIC, config.TASK_KIND_APK_PIN, config.TASK_KIND_PACKAGE_UPGRADE:
		return config.MQTT_TOPIC_PREFIX + connectID + config.MQTT_TOPIC_RX_TASK, nil
	case config.TASK_KIND_CONFIG:
		return config.MQTT_TOPIC_PREFIX + connectID + config.MQTT_TOPIC_RX_CONFIG, nil
	case config.TASK_KIND_SYSTEM_UPGRADE:
		return config.MQTT_TOPIC_PREFIX + connectID + config.MQTT_TOPIC_RX_UPGRADE, nil
	default:
		return "", errUnknownTaskKind
	}
}
