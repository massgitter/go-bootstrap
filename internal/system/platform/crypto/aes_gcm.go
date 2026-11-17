package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
)

// Sha256Hex returns lowercase hexadecimal representation of SHA-256 hash.
func Sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// EncryptPayload encrypts plaintext bytes with AES-256-GCM using the provided 32-byte key.
// It returns hex-encoded ciphertext, iv, authTag, and SHA-256 checksum.
func EncryptPayload(plaintext []byte, key []byte) (ciphertextHex, ivHex, authTagHex, checksumHex string, err error) {
	if len(key) != 32 {
		return "", "", "", "", fmt.Errorf("encryption key must be 32 bytes, got %d", len(key))
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", "", "", "", fmt.Errorf("create aes cipher: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", "", "", "", fmt.Errorf("create gcm: %w", err)
	}

	iv := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, iv); err != nil {
		return "", "", "", "", fmt.Errorf("generate random iv: %w", err)
	}

	sealed := gcm.Seal(nil, iv, plaintext, nil)
	overhead := gcm.Overhead()
	if len(sealed) < overhead {
		return "", "", "", "", errors.New("invalid sealed ciphertext")
	}

	ciphertext := sealed[:len(sealed)-overhead]
	authTag := sealed[len(sealed)-overhead:]
	checksum := Sha256Hex(plaintext)

	return hex.EncodeToString(ciphertext), hex.EncodeToString(iv), hex.EncodeToString(authTag), checksum, nil
}

// DecryptPayload decrypts hex-encoded ciphertext, iv, and authTag using AES-256-GCM and verifies SHA-256 checksum.
func DecryptPayload(ciphertextHex, ivHex, authTagHex string, key []byte, expectedChecksum string) ([]byte, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("decryption key must be 32 bytes, got %d", len(key))
	}

	ciphertext, err := hex.DecodeString(ciphertextHex)
	if err != nil {
		return nil, fmt.Errorf("decode ciphertext hex: %w", err)
	}

	iv, err := hex.DecodeString(ivHex)
	if err != nil {
		return nil, fmt.Errorf("decode iv hex: %w", err)
	}

	authTag, err := hex.DecodeString(authTagHex)
	if err != nil {
		return nil, fmt.Errorf("decode authTag hex: %w", err)
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create aes cipher: %w", err)
	}

	gcm, err := cipher.NewGCMWithNonceSize(block, len(iv))
	if err != nil {
		return nil, fmt.Errorf("create gcm with nonce size %d: %w", len(iv), err)
	}

	combined := append(ciphertext, authTag...)
	plaintext, err := gcm.Open(nil, iv, combined, nil)
	if err != nil {
		return nil, fmt.Errorf("decrypt payload (tag verification failed): %w", err)
	}

	if expectedChecksum != "" {
		calculated := Sha256Hex(plaintext)
		if calculated != expectedChecksum {
			return nil, fmt.Errorf("checksum mismatch: expected %s, got %s", expectedChecksum, calculated)
		}
	}

	return plaintext, nil
}
