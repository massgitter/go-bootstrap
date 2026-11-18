package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"go-bootstrap/internal/system/platform/crypto"
)

func TestBasicAuth_EncryptedAuth(t *testing.T) {
	key := "01234567890123456789012345678901"
	iv := "123456789012"
	encString, err := crypto.EncodeEncryptedBasicAuth("admin", "password123", key, iv)
	if err != nil {
		t.Fatalf("encode encrypted basic auth: %v", err)
	}

	mw, err := BasicAuth(BasicAuthConfig{
		EncryptedAuth: encString,
		SecretKey:     key,
		IV:            iv,
	}, false)
	if err != nil {
		t.Fatalf("create basic auth middleware: %v", err)
	}

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))

	// 1. Missing Authorization header -> 401
	req1 := httptest.NewRequest(http.MethodGet, "/admin", nil)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 Unauthorized, got %d", rec1.Code)
	}
	if rec1.Header().Get("WWW-Authenticate") != `Basic realm="Restricted"` {
		t.Fatalf("expected WWW-Authenticate header, got %q", rec1.Header().Get("WWW-Authenticate"))
	}

	// 2. Wrong credentials -> 401
	req2 := httptest.NewRequest(http.MethodGet, "/admin", nil)
	req2.SetBasicAuth("admin", "wrongpassword")
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 Unauthorized, got %d", rec2.Code)
	}

	// 3. Valid credentials -> 200
	req3 := httptest.NewRequest(http.MethodGet, "/admin", nil)
	req3.SetBasicAuth("admin", "password123")
	rec3 := httptest.NewRecorder()
	handler.ServeHTTP(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rec3.Code)
	}
}

func TestBasicAuth_EncryptedVaultCredentials(t *testing.T) {
	key := "01234567890123456789012345678901"
	iv := "123456789012"
	encString, err := crypto.EncodeEncryptedBasicAuth("vault_user", "vault_secret_999", key, iv)
	if err != nil {
		t.Fatalf("encode encrypted basic auth: %v", err)
	}

	mw, err := BasicAuth(BasicAuthConfig{
		EncryptedAuth: encString,
		SecretKey:     key,
		IV:            iv,
	}, false)
	if err != nil {
		t.Fatalf("create basic auth middleware with encrypted creds: %v", err)
	}

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/webhook", nil)
	req.SetBasicAuth("vault_user", "vault_secret_999")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK with decrypted credentials, got %d", rec.Code)
	}
}
