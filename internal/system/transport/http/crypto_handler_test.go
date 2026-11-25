package http

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"go-bootstrap/internal/system/config"
	"go-bootstrap/internal/system/platform/crypto"
)

func TestCryptoHandler_EncryptAndDecryptBasicAuth(t *testing.T) {
	defaultKey := "01234567890123456789012345678901" // 32 bytes
	defaultIV := "123456789012"                      // 12 bytes

	cfg := config.Config{
		Crypto: config.CryptoConfig{
			PWDSecretKey: defaultKey,
			PWDiv:        defaultIV,
		},
	}

	handler := NewCryptoHandler(cfg, nil)
	router := chi.NewRouter()
	handler.RegisterRoutes(router)

	username := "dashen-bank_44cc"
	password := "KVQzhL03]++Z&q!g4.ZL"

	// 1. Test POST /crypto/encrypt-basic-auth using default config keys
	reqBody, _ := json.Marshal(EncryptBasicAuthRequest{
		Username: username,
		Password: password,
	})
	req := httptest.NewRequest(http.MethodPost, "/crypto/encrypt-basic-auth", bytes.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d, body: %s", rec.Code, rec.Body.String())
	}

	var encEnvelope struct {
		Data EncryptBasicAuthResponse `json:"data"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&encEnvelope); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	encResp := encEnvelope.Data

	if encResp.EncryptedData == "" {
		t.Fatalf("expected non-empty encryptedData")
	}

	// Verify it matches Node.js exact vector output
	expectedEncrypted := "78b5385a8ef534bc778ac4b8088cefcc5c07d504ddefaccf04d9de917e454efb4fbaab6048440db45b6695b9ead65e6728e1b2bc.92a204b8c6f23d698fe2911626c22a14"
	if encResp.EncryptedData != expectedEncrypted {
		t.Errorf("expected encryptedData %s, got %s", expectedEncrypted, encResp.EncryptedData)
	}

	// 2. Test POST /crypto/decrypt-basic-auth
	decReqBody, _ := json.Marshal(DecryptBasicAuthRequest{
		EncryptedData: encResp.EncryptedData,
	})
	decReq := httptest.NewRequest(http.MethodPost, "/crypto/decrypt-basic-auth", bytes.NewReader(decReqBody))
	decReq.Header.Set("Content-Type", "application/json")
	decRec := httptest.NewRecorder()

	router.ServeHTTP(decRec, decReq)

	if decRec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d, body: %s", decRec.Code, decRec.Body.String())
	}

	var decEnvelope struct {
		Data DecryptBasicAuthResponse `json:"data"`
	}
	if err := json.NewDecoder(decRec.Body).Decode(&decEnvelope); err != nil {
		t.Fatalf("failed to decode decrypt response: %v", err)
	}
	decResp := decEnvelope.Data

	if decResp.Username != username || decResp.Password != password {
		t.Errorf("decrypted credentials mismatch: got %s:%s, want %s:%s", decResp.Username, decResp.Password, username, password)
	}
}

func TestCryptoHandler_CustomKeysOverride(t *testing.T) {
	customKey := "abcdef0123456789abcdef0123456789" // 32 bytes
	customIV := "987654321012"                      // 12 bytes

	handler := NewCryptoHandler(config.Config{}, nil)
	router := chi.NewRouter()
	handler.RegisterRoutes(router)

	username := "dubepay"
	password := "Su93r@pp2025"

	reqBody, _ := json.Marshal(EncryptBasicAuthRequest{
		Username:  username,
		Password:  password,
		SecretKey: customKey,
		IV:        customIV,
	})
	req := httptest.NewRequest(http.MethodPost, "/crypto/encrypt-basic-auth", bytes.NewReader(reqBody))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()

	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d, body: %s", rec.Code, rec.Body.String())
	}

	var encEnvelope struct {
		Data EncryptBasicAuthResponse `json:"data"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&encEnvelope); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	encResp := encEnvelope.Data

	// Verify using platform crypto decrypt directly
	u, p, err := crypto.DecryptBasicAuth(encResp.EncryptedData, customKey, customIV)
	if err != nil {
		t.Fatalf("direct decrypt failed: %v", err)
	}
	if u != username || p != password {
		t.Errorf("mismatch: got %s:%s, want %s:%s", u, p, username, password)
	}
}

func TestCryptoHandler_ValidationErrors(t *testing.T) {
	handler := NewCryptoHandler(config.Config{}, nil)
	router := chi.NewRouter()
	handler.RegisterRoutes(router)

	// 1. Missing username and password
	reqBody, _ := json.Marshal(EncryptBasicAuthRequest{})
	req := httptest.NewRequest(http.MethodPost, "/crypto/encrypt-basic-auth", bytes.NewReader(reqBody))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected status 400 for empty credentials, got %d", rec.Code)
	}

	// 2. Missing secret key and IV
	reqBody2, _ := json.Marshal(EncryptBasicAuthRequest{
		Username: "admin",
		Password: "password",
	})
	req2 := httptest.NewRequest(http.MethodPost, "/crypto/encrypt-basic-auth", bytes.NewReader(reqBody2))
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, req2)

	if rec2.Code != http.StatusBadRequest {
		t.Errorf("expected status 400 for missing keys, got %d", rec2.Code)
	}

	// 3. Malformed JSON
	req3 := httptest.NewRequest(http.MethodPost, "/crypto/encrypt-basic-auth", bytes.NewReader([]byte("{invalid-json")))
	rec3 := httptest.NewRecorder()
	router.ServeHTTP(rec3, req3)

	if rec3.Code != http.StatusBadRequest {
		t.Errorf("expected status 400 for malformed json, got %d", rec3.Code)
	}
}
