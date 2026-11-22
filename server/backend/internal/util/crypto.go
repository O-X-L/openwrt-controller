package util

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"

	"golang.org/x/crypto/pbkdf2"
)

func pkcs7Pad(data []byte, blockSize int) []byte {
	padding := blockSize - len(data)%blockSize
	padText := bytes.Repeat([]byte{byte(padding)}, padding)
	return append(data, padText...)
}

// Equivalent of encrypting a string using the OpenSSL-CLI:
//   - echo "<plaintext>" | openssl enc -aes256 -pbkdf2 -a -e -k <pwd>
//
// The result is the OpenSSL container format ("Salted__" + 8-byte salt +
// AES-256-CBC, key and IV from PBKDF2-HMAC-SHA256 with 10000 iterations), so
// any OpenSSL can decrypt it:
//   - echo "<encrypted>" | openssl enc -aes256 -pbkdf2 -a -d -k <pwd>
//
// On the device, client/setup.sh deliberately does NOT use the openssl CLI (it
// would pull libopenssl3 onto the device): its decrypt_config derives the key
// with PBKDF2 in lua-eco and decrypts with uencrypt (mbedTLS) - see
// docs_dev/client/setup.md. scripts/dev/test_integration_device_decrypt.sh checks that
// against blobs produced by this function.
func EncryptAES256OpenSSL(plaintext []byte, passphrase string) (string, error) {
	salt := make([]byte, 8)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return "", err
	}

	keyIV := pbkdf2.Key([]byte(passphrase), salt, 10000, 48, sha256.New)
	key := keyIV[:32]
	iv := keyIV[32:]

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}

	paddedData := pkcs7Pad(plaintext, aes.BlockSize)
	ciphertext := make([]byte, len(paddedData))

	mode := cipher.NewCBCEncrypter(block, iv)
	mode.CryptBlocks(ciphertext, paddedData)

	payload := append([]byte("Salted__"), salt...)
	payload = append(payload, ciphertext...)

	return base64.StdEncoding.EncodeToString(payload), nil
}

func decryptAES256OpenSSL(encrypted, passphrase string) (string, error) {
	data, err := base64.StdEncoding.DecodeString(encrypted)
	if err != nil {
		return "", err
	}

	if len(data) < 16 || string(data[:8]) != "Salted__" {
		return "", errors.New("invalid openssl format")
	}

	salt := data[8:16]
	ciphertext := data[16:]

	keyIV := pbkdf2.Key([]byte(passphrase), salt, 10000, 48, sha256.New)
	key := keyIV[:32]
	iv := keyIV[32:]

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}

	if len(ciphertext)%aes.BlockSize != 0 {
		return "", errors.New("ciphertext is not a multiple of the block size")
	}

	mode := cipher.NewCBCDecrypter(block, iv)
	plaintext := make([]byte, len(ciphertext))
	mode.CryptBlocks(plaintext, ciphertext)

	// PKCS7 Unpad
	paddingLen := int(plaintext[len(plaintext)-1])
	if paddingLen == 0 || paddingLen > aes.BlockSize {
		return "", errors.New("invalid pkcs7 padding")
	}

	return string(plaintext[:len(plaintext)-paddingLen]), nil
}
