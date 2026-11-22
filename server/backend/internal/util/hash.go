package util

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/argon2"
)

const (
	Argon2Memory      = 64 * 1024 // 64MB
	Argon2Iterations  = 3
	Argon2Parallelism = 2
	Argon2SaltLength  = 16
	Argon2KeyLength   = 32
)

// Argon2HashSecret generates an argon2 string-hash from a secret (e.g. a
// device's connect_key), so it never has to be stored in plaintext.
func Argon2HashSecret(secret string) (string, error) {
	salt := make([]byte, Argon2SaltLength)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}

	hash := argon2.Key([]byte(secret), salt, Argon2Iterations, Argon2Memory, Argon2Parallelism, Argon2KeyLength)

	b64Salt := base64.RawStdEncoding.EncodeToString(salt)
	b64Hash := base64.RawStdEncoding.EncodeToString(hash)

	return fmt.Sprintf(
		"$argon2d$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, Argon2Memory, Argon2Iterations, Argon2Parallelism, b64Salt, b64Hash,
	), nil
}

// Argon2CompareSecret checks if a secret matches an argon2 string-hash.
func Argon2CompareSecret(secret, encodedHash string) (bool, error) {
	parts := strings.Split(encodedHash, "$")
	if len(parts) != 6 {
		return false, errors.New("invalid hash format")
	}

	var mem, iter uint32
	var par uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &mem, &iter, &par); err != nil {
		return false, err
	}

	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, err
	}

	decodedHash, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false, err
	}

	comparisonHash := argon2.Key([]byte(secret), salt, iter, mem, par, uint32(len(decodedHash)))

	return subtle.ConstantTimeCompare(decodedHash, comparisonHash) == 1, nil
}

// IsValidArgon2Hash reports whether encodedHash is a well-formed Argon2
// string-hash in the exact format Argon2HashSecret produces - used to
// validate OWC_INITIAL_ADMIN_PWD_HASH at startup so a typo is caught before
// the admin is left with an unusable password.
func IsValidArgon2Hash(encodedHash string) bool {
	parts := strings.Split(encodedHash, "$")
	if len(parts) != 6 || parts[1] != "argon2d" {
		return false
	}
	var mem, iter uint32
	var par uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &mem, &iter, &par); err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil || len(salt) == 0 {
		return false
	}
	hash, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(hash) == 0 {
		return false
	}
	return true
}

// ShortHashMAC returns a short, deterministic pseudonym for a Wi-Fi client's
// MAC address (SHA-256 truncated to 12 hex chars, the "git short hash" shape)
// - enough to correlate a client across samples without storing the raw
// address. Unsalted on purpose (kept simple, and toggleable at the call site
// via config.GetWifiClientMACHashing): reversing it means brute-forcing the
// ~2^48 MAC space, so treat it as "not casually readable", not as strong
// pseudonymization against a determined attacker.
func ShortHashMAC(mac string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(mac)))
	return hex.EncodeToString(sum[:])[:12]
}
