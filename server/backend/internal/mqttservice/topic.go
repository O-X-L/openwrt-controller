package mqttservice

import (
	"errors"
	"strings"

	"controller/internal/config"
)

var ErrUnrecognizedTopic = errors.New("topic does not match the expected openwrt/<connect_id>/... layout")

// ConnectIDFromTopic extracts the connect_id out of a topic shaped like
// "openwrt/<connect_id><suffix>" (see Design.md's "Device Identity" section
// and client/package/controller-agent/files/usr/sbin/controller-agent.lua's topic constants).
func ConnectIDFromTopic(topic, suffix string) (string, error) {
	if !strings.HasPrefix(topic, config.MQTT_TOPIC_PREFIX) || !strings.HasSuffix(topic, suffix) {
		return "", ErrUnrecognizedTopic
	}
	connectID := strings.TrimSuffix(strings.TrimPrefix(topic, config.MQTT_TOPIC_PREFIX), suffix)
	if connectID == "" {
		return "", ErrUnrecognizedTopic
	}
	return connectID, nil
}
