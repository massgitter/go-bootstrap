package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequireInternalSecret(t *testing.T) {
	mw := RequireInternalSecret("my-secret-key")
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Missing header -> 401
	req1 := httptest.NewRequest(http.MethodGet, "/internal", nil)
	w1 := httptest.NewRecorder()
	handler.ServeHTTP(w1, req1)
	if w1.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w1.Code)
	}

	// Wrong header -> 401
	req2 := httptest.NewRequest(http.MethodGet, "/internal", nil)
	req2.Header.Set(InternalSecretHeader, "wrong-secret")
	w2 := httptest.NewRecorder()
	handler.ServeHTTP(w2, req2)
	if w2.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w2.Code)
	}

	// Correct header -> 200
	req3 := httptest.NewRequest(http.MethodGet, "/internal", nil)
	req3.Header.Set(InternalSecretHeader, "my-secret-key")
	w3 := httptest.NewRecorder()
	handler.ServeHTTP(w3, req3)
	if w3.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w3.Code)
	}
}
