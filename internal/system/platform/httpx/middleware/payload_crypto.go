package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"go-bootstrap/internal/system/platform/crypto"
	"go-bootstrap/internal/system/platform/httpx"
)

type KeyProvider interface {
	GetServerPrivateKey(ctx context.Context) (string, error)
}

type StaticKeyProvider string

func (s StaticKeyProvider) GetServerPrivateKey(ctx context.Context) (string, error) {
	if strings.TrimSpace(string(s)) == "" {
		return "", fmt.Errorf("server private key is not configured")
	}
	return string(s), nil
}

// RedisGetter abstracts key retrieval from Redis or any distributed cache store.
type RedisGetter interface {
	Get(ctx context.Context, key string) (string, error)
}

// RedisKeyProvider fetches the active server private key dynamically from Redis,
// matching the production banking microservices pattern (default key: "SERVER_PRIVATE_KEY").
type RedisKeyProvider struct {
	client RedisGetter
	key    string
}

func NewRedisKeyProvider(client RedisGetter, key ...string) *RedisKeyProvider {
	k := "SERVER_PRIVATE_KEY"
	if len(key) > 0 && key[0] != "" {
		k = key[0]
	}
	return &RedisKeyProvider{client: client, key: k}
}

func (r *RedisKeyProvider) GetServerPrivateKey(ctx context.Context) (string, error) {
	if r.client == nil {
		return "", fmt.Errorf("redis key provider: redis client is nil")
	}
	val, err := r.client.Get(ctx, r.key)
	if err != nil {
		return "", fmt.Errorf("fetch %s from redis: %w", r.key, err)
	}
	val = strings.TrimSpace(val)
	if val == "" {
		return "", fmt.Errorf("server private key (%s) in redis is empty", r.key)
	}
	return val, nil
}

type EncryptedRequestBody struct {
	EncryptedPayload string `json:"encryptedPayload"`
	IV               string `json:"iv"`
	AuthTag          string `json:"authTag"`
	Timestamp        any    `json:"timestamp,omitempty"`
	ClientPublicKey  string `json:"clientPublicKey"`
}

type decryptedEnvelope struct {
	Payload  string `json:"payload"`
	Checksum string `json:"checksum"`
}

// PayloadCrypto returns a middleware that decrypts incoming mobile client payloads
// using secp256k1 ECDH key exchange and AES-256-GCM.
func PayloadCrypto(provider KeyProvider, devBypass bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost && r.Method != http.MethodPut && r.Method != http.MethodPatch {
				next.ServeHTTP(w, r)
				return
			}

			if r.Body == nil || r.ContentLength == 0 {
				next.ServeHTTP(w, r)
				return
			}

			rawBody, err := io.ReadAll(r.Body)
			if err != nil {
				httpx.WriteJSON(w, r, http.StatusBadRequest, map[string]string{"error": "Failed to read request body"})
				return
			}
			_ = r.Body.Close()

			var encReq EncryptedRequestBody
			if err := json.Unmarshal(rawBody, &encReq); err != nil || encReq.EncryptedPayload == "" {
				if devBypass {
					// In dev mode, allow plaintext JSON
					r.Body = io.NopCloser(bytes.NewReader(rawBody))
					next.ServeHTTP(w, r)
					return
				}
				httpx.WriteJSON(w, r, http.StatusBadRequest, map[string]string{"error": "Encrypted payload is required"})
				return
			}

			if encReq.ClientPublicKey == "" || encReq.IV == "" || encReq.AuthTag == "" {
				httpx.WriteJSON(w, r, http.StatusBadRequest, map[string]string{"error": "Missing clientPublicKey, iv, or authTag"})
				return
			}

			serverPrivHex, err := provider.GetServerPrivateKey(r.Context())
			if err != nil {
				httpx.WriteJSON(w, r, http.StatusInternalServerError, map[string]string{"error": "Server encryption key unavailable"})
				return
			}

			sharedSecret, err := crypto.ComputeSharedSecret(serverPrivHex, encReq.ClientPublicKey)
			if err != nil {
				httpx.WriteJSON(w, r, http.StatusBadRequest, map[string]string{"error": "Invalid client public key"})
				return
			}

			decrypted, err := crypto.DecryptPayload(encReq.EncryptedPayload, encReq.IV, encReq.AuthTag, sharedSecret, "")
			if err != nil {
				httpx.WriteJSON(w, r, http.StatusBadRequest, map[string]string{"error": "Failed to decrypt payload: auth tag mismatch"})
				return
			}

			// Check if payload is wrapped in {"payload": "...", "checksum": "..."}
			var envelope decryptedEnvelope
			if err := json.Unmarshal(decrypted, &envelope); err == nil && envelope.Payload != "" && envelope.Checksum != "" {
				calculated := crypto.Sha256Hex([]byte(envelope.Payload))
				if calculated != envelope.Checksum {
					httpx.WriteJSON(w, r, http.StatusBadRequest, map[string]string{"error": "Payload checksum verification failed"})
					return
				}
				decrypted = []byte(envelope.Payload)
			}

			ctx := httpx.WithClientPublicKey(r.Context(), encReq.ClientPublicKey)
			r = r.WithContext(ctx)
			r.Body = io.NopCloser(bytes.NewReader(decrypted))
			r.ContentLength = int64(len(decrypted))

			next.ServeHTTP(w, r)
		})
	}
}
