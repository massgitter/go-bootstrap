package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"go-bootstrap/internal/system/platform/crypto"
	"go-bootstrap/internal/system/platform/httpx"
)

func TestPayloadCryptoMiddleware_DevBypass(t *testing.T) {
	mw := PayloadCrypto(StaticKeyProvider(""), true)

	called := false
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		body, _ := io.ReadAll(r.Body)
		if string(body) != `{"test":"direct"}` {
			t.Fatalf("unexpected body: %s", string(body))
		}
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/test", bytes.NewBufferString(`{"test":"direct"}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if !called || rec.Code != http.StatusOK {
		t.Fatalf("expected handler called with 200, got status %d", rec.Code)
	}
}

func TestPayloadCryptoMiddleware_SuccessfulDecryption(t *testing.T) {
	serverPriv, serverPub, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate server keypair: %v", err)
	}

	clientPriv, clientPub, err := crypto.GenerateKeyPair()
	if err != nil {
		t.Fatalf("generate client keypair: %v", err)
	}

	// Client computes shared secret using server's public key
	clientSharedSecret, err := crypto.ComputeSharedSecret(clientPriv, serverPub)
	if err != nil {
		t.Fatalf("compute client shared secret: %v", err)
	}

	plaintextJSON := `{"accountNumber":"1000987654","amount":150.00}`
	cipherHex, ivHex, tagHex, _, err := crypto.EncryptPayload([]byte(plaintextJSON), clientSharedSecret)
	if err != nil {
		t.Fatalf("encrypt payload: %v", err)
	}

	encReq := EncryptedRequestBody{
		EncryptedPayload: cipherHex,
		IV:               ivHex,
		AuthTag:          tagHex,
		ClientPublicKey:  clientPub,
	}
	bodyBytes, _ := json.Marshal(encReq)

	mw := PayloadCrypto(StaticKeyProvider(serverPriv), false)

	called := false
	var receivedKey string
	var receivedBody string

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		receivedKey = httpx.ClientPublicKeyFromContext(r.Context())
		b, _ := io.ReadAll(r.Body)
		receivedBody = string(b)
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/transfer", bytes.NewReader(bodyBytes))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if !called || rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got status %d, body %s", rec.Code, rec.Body.String())
	}

	if receivedKey != clientPub {
		t.Fatalf("expected client public key %q, got %q", clientPub, receivedKey)
	}

	if receivedBody != plaintextJSON {
		t.Fatalf("expected decrypted body %s, got %s", plaintextJSON, receivedBody)
	}
}

func TestPayloadCryptoMiddleware_TamperedPayloadRejected(t *testing.T) {
	serverPriv, _, _ := crypto.GenerateKeyPair()
	_, clientPub, _ := crypto.GenerateKeyPair()

	encReq := EncryptedRequestBody{
		EncryptedPayload: "deadbeef",
		IV:               "112233445566778899001122",
		AuthTag:          "aabbccddeeff00112233445566778899",
		ClientPublicKey:  clientPub,
	}
	bodyBytes, _ := json.Marshal(encReq)

	mw := PayloadCrypto(StaticKeyProvider(serverPriv), false)

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("handler should not be called on corrupted payload")
	}))

	req := httptest.NewRequest(http.MethodPost, "/transfer", bytes.NewReader(bodyBytes))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request, got status %d", rec.Code)
	}
}

type mockRedisClient struct {
	data map[string]string
}

func (m *mockRedisClient) Get(ctx context.Context, key string) (string, error) {
	if val, ok := m.data[key]; ok {
		return val, nil
	}
	return "", fmt.Errorf("redis: nil")
}

func TestRedisKeyProvider(t *testing.T) {
	mockRedis := &mockRedisClient{
		data: map[string]string{
			"SERVER_PRIVATE_KEY": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		},
	}

	provider := NewRedisKeyProvider(mockRedis)
	key, err := provider.GetServerPrivateKey(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if key != "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" {
		t.Fatalf("expected private key, got %q", key)
	}

	// Missing key test
	mockRedis.data["SERVER_PRIVATE_KEY"] = ""
	if _, err := provider.GetServerPrivateKey(context.Background()); err == nil {
		t.Fatal("expected error on empty key, got nil")
	}
}

