package middleware

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestIdempotency_BypassesReadMethods(t *testing.T) {
	store := NewMemoryIdempotencyStore()
	mw := Idempotency(IdempotencyConfig{
		Store:         store,
		RequireHeader: true, // Should still pass GET through
	})

	called := false
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/items", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if !called {
		t.Fatal("expected GET request to bypass idempotency check")
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rec.Code)
	}
}

func TestIdempotency_RequireHeader(t *testing.T) {
	store := NewMemoryIdempotencyStore()
	mw := Idempotency(IdempotencyConfig{
		Store:         store,
		RequireHeader: true,
	})

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// POST without Idempotency-Key
	req := httptest.NewRequest(http.MethodPost, "/cards/issue", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request when header required, got %d", rec.Code)
	}
}

func TestIdempotency_FirstCallAndReplay(t *testing.T) {
	store := NewMemoryIdempotencyStore()
	mw := Idempotency(IdempotencyConfig{
		Store:       store,
		ResponseTTL: 10 * time.Minute,
	})

	var executionCount int32
	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count := atomic.AddInt32(&executionCount, 1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"orderId":"order-` + string(rune('0'+count)) + `"}`))
	}))

	key := "client-req-uuid-12345"

	// First execution
	req1 := httptest.NewRequest(http.MethodPost, "/cards/issue", nil)
	req1.Header.Set("Idempotency-Key", key)
	rec1 := httptest.NewRecorder()
	handler.ServeHTTP(rec1, req1)

	if rec1.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created on first call, got %d", rec1.Code)
	}
	if atomic.LoadInt32(&executionCount) != 1 {
		t.Fatalf("expected handler executed once, got %d", executionCount)
	}
	body1 := rec1.Body.String()
	if body1 != `{"orderId":"order-1"}` {
		t.Fatalf("unexpected body on first call: %s", body1)
	}

	// Second execution with same key (Replay)
	req2 := httptest.NewRequest(http.MethodPost, "/cards/issue", nil)
	req2.Header.Set("Idempotency-Key", key)
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, req2)

	if rec2.Code != http.StatusCreated {
		t.Fatalf("expected 201 Created on replay call, got %d", rec2.Code)
	}
	if rec2.Header().Get("X-Cache") != "IDEMPOTENT-REPLAY" {
		t.Fatalf("expected X-Cache 'IDEMPOTENT-REPLAY', got %q", rec2.Header().Get("X-Cache"))
	}
	// Handler must NOT have been called a second time
	if atomic.LoadInt32(&executionCount) != 1 {
		t.Fatalf("handler was invoked multiple times: %d", executionCount)
	}
	body2 := rec2.Body.String()
	if body2 != body1 {
		t.Fatalf("expected identical replayed body, got %s vs %s", body2, body1)
	}
}

func TestIdempotency_ConcurrentConflict(t *testing.T) {
	store := NewMemoryIdempotencyStore()
	key := "concurrent-key-999"

	// Pre-lock the key to simulate an in-flight request
	locked, err := store.Lock(context.Background(), key, 30*time.Second)
	if err != nil || !locked {
		t.Fatalf("failed to acquire initial lock")
	}

	mw := Idempotency(IdempotencyConfig{
		Store: store,
	})

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/transfer", nil)
	req.Header.Set("Idempotency-Key", key)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict for concurrent request, got %d", rec.Code)
	}
}

func TestIdempotency_UnlocksOn5xx(t *testing.T) {
	store := NewMemoryIdempotencyStore()
	mw := Idempotency(IdempotencyConfig{
		Store: store,
	})

	key := "failing-call-key"

	handler := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"cbs downstream timeout"}`))
	}))

	req := httptest.NewRequest(http.MethodPost, "/debit", nil)
	req.Header.Set("Idempotency-Key", key)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 error, got %d", rec.Code)
	}

	// Verify that the key is unlocked and not cached so caller can retry
	cached, found, err := store.Get(context.Background(), key)
	if err != nil || found || cached != nil {
		t.Fatal("expected 5xx response not to be cached")
	}

	// Should be able to acquire lock again immediately
	locked, err := store.Lock(context.Background(), key, 10*time.Second)
	if err != nil || !locked {
		t.Fatal("expected key to be unlocked after 5xx error")
	}
}

// Suppress unused import warnings
var _ = io.EOF
