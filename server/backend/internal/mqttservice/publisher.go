package mqttservice

import (
	"errors"

	"controller/internal/config"
)

var errUnknownTaskKind = errors.New("unknown task kind")

// Publisher hands a task/config payload off for delivery to a device's rx
// topic - the interface internal/apiserver's task handlers depend on, kept
// separate from Broker since callers only need "publish for this device",
// not raw topic-level pub/sub.
type Publisher interface {
	Publish(connectID, kind, payloadJSON string) error
	// IsDeviceConnected reports whether connectID currently holds a live
	// broker connection - see EmbeddedBroker.IsDeviceConnected's doc
	// comment. internal/scheduler uses this to skip dispatching a
	// monitoring-task to a device that isn't there to receive it.
	IsDeviceConnected(connectID string) bool
}

// LocalPublisher implements Publisher by resolving the topic and publishing
// directly against the embedded broker in-process - the single-binary
// replacement for the HTTP hop to a separate mqtt-service process this
// project used before the API server and the broker ran in the same
// process.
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
	case config.TASK_KIND_GENERIC, config.TASK_KIND_APK_PIN:
		// apk_pin rides the same rx/task topic as generic - the agent routes it
		// to handle_apk_pin based on the payload shape (see types.AgentApkPinPayload).
		return config.MQTT_TOPIC_PREFIX + connectID + config.MQTT_TOPIC_RX_TASK, nil
	case config.TASK_KIND_CONFIG:
		return config.MQTT_TOPIC_PREFIX + connectID + config.MQTT_TOPIC_RX_CONFIG, nil
	case config.TASK_KIND_SYSTEM_UPGRADE:
		return config.MQTT_TOPIC_PREFIX + connectID + config.MQTT_TOPIC_RX_UPGRADE, nil
	default:
		return "", errUnknownTaskKind
	}
}
