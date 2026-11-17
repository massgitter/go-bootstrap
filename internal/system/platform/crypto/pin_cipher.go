package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// EncryptPassword encrypts a sensitive password or PIN using AES-GCM.
// Returns formatted string "hex(ciphertext):hex(authTag)".
func EncryptPassword(plaintext string, key, iv []byte) (string, error) {
	if len(key) != 32 {
		return "", fmt.Errorf("password key must be 32 bytes, got %d", len(key))
	}
	if len(iv) == 0 {
		return "", errors.New("password iv must not be empty")
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("create aes cipher: %w", err)
	}

	gcm, err := cipher.NewGCMWithNonceSize(block, len(iv))
	if err != nil {
		return "", fmt.Errorf("create gcm: %w", err)
	}

	sealed := gcm.Seal(nil, iv, []byte(plaintext), nil)
	overhead := gcm.Overhead()
	if len(sealed) < overhead {
		return "", errors.New("invalid sealed ciphertext")
	}

	cipherText := sealed[:len(sealed)-overhead]
	authTag := sealed[len(sealed)-overhead:]

	return hex.EncodeToString(cipherText) + ":" + hex.EncodeToString(authTag), nil
}

// DecryptPassword decrypts a password or PIN from format "hex(ciphertext):hex(authTag)".
func DecryptPassword(cipherValue string, key, iv []byte) (string, error) {
	if len(key) != 32 {
		return "", fmt.Errorf("password key must be 32 bytes, got %d", len(key))
	}
	if len(iv) == 0 {
		return "", errors.New("password iv must not be empty")
	}

	parts := strings.Split(cipherValue, ":")
	if len(parts) != 2 {
		return "", errors.New("invalid cipher format, expected hex(cipher):hex(authTag)")
	}

	cipherText, err := hex.DecodeString(parts[0])
	if err != nil {
		return "", fmt.Errorf("decode ciphertext hex: %w", err)
	}

	authTag, err := hex.DecodeString(parts[1])
	if err != nil {
		return "", fmt.Errorf("decode authTag hex: %w", err)
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("create aes cipher: %w", err)
	}

	gcm, err := cipher.NewGCMWithNonceSize(block, len(iv))
	if err != nil {
		return "", fmt.Errorf("create gcm: %w", err)
	}

	combined := append(cipherText, authTag...)
	plaintextBytes, err := gcm.Open(nil, iv, combined, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt password (auth failed): %w", err)
	}

	return string(plaintextBytes), nil
}
