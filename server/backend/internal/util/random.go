package util

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
)

// GenerateToken returns a URL-safe base64 token of the given byte-length.
func GenerateToken(length int) string {
	b := make([]byte, length)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// GenerateHexID returns a lowercase-hex token of the given byte-length. It is
// safe to use as a Certificate CN, MQTT username/ClientID and topic segment.
func GenerateHexID(length int) string {
	b := make([]byte, length)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// GenerateConnectID creates a new device identity token, see Design.md's
// "Device Identity" section - it is used as the Certificate CN, MQTT
// username/ClientID and MQTT topic namespace all at once.
func GenerateConnectID() string {
	return GenerateHexID(8)
}

// GenerateConnectKey creates a new device secret, used as the MQTT password.
func GenerateConnectKey() string {
	return GenerateToken(32)
}
