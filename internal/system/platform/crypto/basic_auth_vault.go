package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// DecodeEncryptedBasicAuth decrypts a Vault or environment encrypted basic auth string
// formatted as "<cipherHex>.<authTagHex>" (or with a colon separator).
// The decrypted text is base64-decoded into "username:password".
func DecodeEncryptedBasicAuth(encryptedBasicAuth string, secretKey, iv string) (username, password string, err error) {
	encryptedBasicAuth = strings.TrimSpace(encryptedBasicAuth)
	if encryptedBasicAuth == "" {
		return "", "", errors.New("empty encrypted basic auth payload")
	}

	var cipherText, authTag string
	if strings.Contains(encryptedBasicAuth, ".") {
		parts := strings.SplitN(encryptedBasicAuth, ".", 2)
		cipherText, authTag = parts[0], parts[1]
	} else if strings.Contains(encryptedBasicAuth, ":") {
		parts := strings.SplitN(encryptedBasicAuth, ":", 2)
		cipherText, authTag = parts[0], parts[1]
	} else {
		return "", "", fmt.Errorf("invalid encrypted basic auth format, expected 'cipher.authTag'")
	}

	if cipherText == "" || authTag == "" {
		return "", "", errors.New("cipher and authTag must not be empty")
	}

	keyBytes := resolveKeyOrIVBytes(secretKey, 32)
	if len(keyBytes) != 32 {
		return "", "", fmt.Errorf("invalid secret key length: got %d, want 32", len(keyBytes))
	}

	nonce := resolveKeyOrIVBytes(iv, 12)
	if len(nonce) == 0 {
		return "", "", errors.New("iv must not be empty")
	}

	cipherBytes, err := hex.DecodeString(cipherText)
	if err != nil {
		return "", "", fmt.Errorf("decode cipher hex: %w", err)
	}

	authTagBytes, err := hex.DecodeString(authTag)
	if err != nil {
		return "", "", fmt.Errorf("decode authTag hex: %w", err)
	}

	block, err := aes.NewCipher(keyBytes)
	if err != nil {
		return "", "", fmt.Errorf("create aes cipher: %w", err)
	}

	gcm, err := cipher.NewGCMWithNonceSize(block, len(nonce))
	if err != nil {
		return "", "", fmt.Errorf("create gcm cipher: %w", err)
	}

	combined := append(cipherBytes, authTagBytes...)
	plaintextBytes, err := gcm.Open(nil, nonce, combined, nil)
	if err != nil {
		return "", "", fmt.Errorf("gcm decryption failed: %w", err)
	}

	decryptedStr := string(plaintextBytes)
	decodedBytes, err := base64.StdEncoding.DecodeString(decryptedStr)
	if err != nil {
		// In case payload was directly plaintext username:password without inner base64
		if u, p, ok := strings.Cut(decryptedStr, ":"); ok && u != "" {
			return u, p, nil
		}
		return "", "", fmt.Errorf("base64 decode decrypted basic auth: %w", err)
	}

	rawCredentials := string(decodedBytes)
	u, p, ok := strings.Cut(rawCredentials, ":")
	if !ok || u == "" {
		return "", "", errors.New("invalid credentials format, expected 'username:password'")
	}

	return u, p, nil
}

// EncryptBasicAuth encrypts username and password using AES-256-GCM, matching the Node/TS crypto snippet.
// It returns "<hexCipher>.<hexAuthTag>".
func EncryptBasicAuth(username, password, secretKey, iv string) (string, error) {
	return EncodeEncryptedBasicAuth(username, password, secretKey, iv)
}

// DecryptBasicAuth decrypts "<hexCipher>.<hexAuthTag>" into username and password.
func DecryptBasicAuth(encryptedBasicAuth, secretKey, iv string) (username, password string, err error) {
	return DecodeEncryptedBasicAuth(encryptedBasicAuth, secretKey, iv)
}

// EncodeEncryptedBasicAuth is a helper for seeding or testing encrypted basic auth payloads.
func EncodeEncryptedBasicAuth(username, password string, secretKey, iv string) (string, error) {
	keyBytes := resolveKeyOrIVBytes(secretKey, 32)
	if len(keyBytes) != 32 {
		return "", fmt.Errorf("invalid secret key length: got %d, want 32", len(keyBytes))
	}

	nonce := resolveKeyOrIVBytes(iv, 12)
	if len(nonce) == 0 {
		return "", errors.New("iv must not be empty")
	}

	credentials := fmt.Sprintf("%s:%s", username, password)
	b64Credentials := base64.StdEncoding.EncodeToString([]byte(credentials))

	block, err := aes.NewCipher(keyBytes)
	if err != nil {
		return "", fmt.Errorf("create aes cipher: %w", err)
	}

	gcm, err := cipher.NewGCMWithNonceSize(block, len(nonce))
	if err != nil {
		return "", fmt.Errorf("create gcm cipher: %w", err)
	}

	sealed := gcm.Seal(nil, nonce, []byte(b64Credentials), nil)
	overhead := gcm.Overhead()
	if len(sealed) < overhead {
		return "", errors.New("invalid sealed ciphertext")
	}

	ciphertext := sealed[:len(sealed)-overhead]
	authTag := sealed[len(sealed)-overhead:]

	return fmt.Sprintf("%s.%s", hex.EncodeToString(ciphertext), hex.EncodeToString(authTag)), nil
}

func resolveKeyOrIVBytes(raw string, targetLen int) []byte {
	bytes := []byte(raw)
	if len(bytes) == targetLen || len(bytes) == 16 {
		return bytes
	}
	if decoded, err := base64.StdEncoding.DecodeString(raw); err == nil && len(decoded) > 0 {
		return decoded
	}
	return bytes
}
