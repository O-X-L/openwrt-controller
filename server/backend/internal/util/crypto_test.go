package util

import (
	"bytes"
	"crypto/aes"
	"encoding/base64"
	"testing"
)

// TestPKCS7Pad validates padding logic against edge cases like empty
// inputs and lengths that exactly match the block size.
func TestPKCS7Pad(t *testing.T) {
	tests := []struct {
		name      string
		input     []byte
		blockSize int
		expected  []byte
	}{
		{
			name:      "Empty input gets full block of padding",
			input:     []byte(""),
			blockSize: 16,
			expected:  bytes.Repeat([]byte{16}, 16),
		},
		{
			name:      "Needs one byte of padding",
			input:     bytes.Repeat([]byte("A"), 15),
			blockSize: 16,
			expected:  append(bytes.Repeat([]byte("A"), 15), 1),
		},
		{
			name:      "Exact block size gets another full block of padding",
			input:     bytes.Repeat([]byte("A"), 16),
			blockSize: 16,
			expected:  append(bytes.Repeat([]byte("A"), 16), bytes.Repeat([]byte{16}, 16)...),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := pkcs7Pad(tt.input, tt.blockSize)
			if !bytes.Equal(result, tt.expected) {
				t.Errorf("expected %x, got %x", tt.expected, result)
			}
		})
	}
}

// TestEncryptAES256OpenSSL_Format checks that the output correctly matches
// the proprietary OpenSSL container format (Salted__ + salt + ciphertext).
func TestEncryptAES256OpenSSL_Format(t *testing.T) {
	encrypted, err := EncryptAES256OpenSSL([]byte("my secret message"), "password")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	decoded, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		t.Fatalf("failed to decode base64: %v", err)
	}

	// 8 bytes signature + 8 bytes salt + at least 16 bytes padded ciphertext
	if len(decoded) < 32 {
		t.Fatalf("decoded string too short: %d bytes", len(decoded))
	}

	if string(decoded[:8]) != "Salted__" {
		t.Errorf("missing 'Salted__' prefix, got: %s", string(decoded[:8]))
	}

	ciphertext := decoded[16:]
	if len(ciphertext)%aes.BlockSize != 0 {
		t.Errorf("ciphertext length %d is not a multiple of %d", len(ciphertext), aes.BlockSize)
	}
}

// TestEncryptAES256OpenSSL_Randomness ensures the 8-byte salt generation
// produces different outputs for identical inputs.
func TestEncryptAES256OpenSSL_Randomness(t *testing.T) {
	res1, _ := EncryptAES256OpenSSL([]byte("static data"), "password")
	res2, _ := EncryptAES256OpenSSL([]byte("static data"), "password")

	if res1 == res2 {
		t.Error("expected different ciphertexts due to random salt, but got identical results")
	}
}

// TestEncryptAES256OpenSSL_RoundTrip uses a local decrypt function
// to guarantee the encrypted payload can be successfully restored.
func TestEncryptAES256OpenSSL_RoundTrip(t *testing.T) {
	plaintext := "this is a very important secret that crosses block boundaries! 123"
	passphrase := "super_secret_key"

	encrypted, err := EncryptAES256OpenSSL([]byte(plaintext), passphrase)
	if err != nil {
		t.Fatalf("encryption failed: %v", err)
	}

	decrypted, err := decryptAES256OpenSSL(encrypted, passphrase)
	if err != nil {
		t.Fatalf("decryption failed: %v", err)
	}

	if decrypted != plaintext {
		t.Errorf("expected '%s', got '%s'", plaintext, decrypted)
	}
}
