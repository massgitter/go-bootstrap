package client

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"go-bootstrap/internal/system/platform/httpx"
)

func TestClient_HeaderPropagation(t *testing.T) {
	var capturedReqID string
	var capturedContentType string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedReqID = r.Header.Get("X-Request-ID")
		capturedContentType = r.Header.Get("Content-Type")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer server.Close()

	c := New(Config{
		BaseURL: server.URL,
		Timeout: 5 * time.Second,
	})

	ctx := httpx.WithRequestID(context.Background(), "req-uuid-999")
	req, _ := http.NewRequest(http.MethodGet, server.URL+"/account", nil)

	resp, err := c.Do(ctx, req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer resp.Body.Close()

	if capturedReqID != "req-uuid-999" {
		t.Fatalf("expected X-Request-ID 'req-uuid-999', got %q", capturedReqID)
	}
	if capturedContentType != "application/json" {
		t.Fatalf("expected Content-Type 'application/json', got %q", capturedContentType)
	}
}

func TestClient_DoWithRetry(t *testing.T) {
	var attempts int32

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		curr := atomic.AddInt32(&attempts, 1)
		if curr < 3 {
			// Fail first 2 attempts with 503
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"data":"success"}`))
	}))
	defer server.Close()

	c := New(Config{
		BaseURL: server.URL,
		Timeout: 5 * time.Second,
	})

	reqFactory := func() (*http.Request, error) {
		return http.NewRequest(http.MethodGet, server.URL+"/ping", nil)
	}

	resp, err := c.DoWithRetry(context.Background(), reqFactory, 3)
	if err != nil {
		t.Fatalf("expected success after retries, got error: %v", err)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	if string(body) != `{"data":"success"}` {
		t.Fatalf("unexpected body: %s", string(body))
	}
	if atomic.LoadInt32(&attempts) != 3 {
		t.Fatalf("expected 3 attempts, got %d", attempts)
	}
}

func TestTokenManager_CacheAndRefresh(t *testing.T) {
	var fetchCount int32

	fetcher := TokenFetcherFunc(func(ctx context.Context) (string, time.Duration, error) {
		count := atomic.AddInt32(&fetchCount, 1)
		return "token-" + string(rune('0'+count)), 100 * time.Millisecond, nil
	})

	mgr := NewTokenManager(fetcher, 20*time.Millisecond)

	// First call fetches token-1
	tok1, err := mgr.GetToken(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tok1 != "token-1" {
		t.Fatalf("expected token-1, got %q", tok1)
	}

	// Second immediate call uses cached token-1
	tok2, err := mgr.GetToken(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tok2 != "token-1" {
		t.Fatalf("expected cached token-1, got %q", tok2)
	}
	if atomic.LoadInt32(&fetchCount) != 1 {
		t.Fatalf("expected fetchCount to be 1, got %d", fetchCount)
	}

	// Wait for expiration
	time.Sleep(120 * time.Millisecond)

	// Next call fetches renewed token-2
	tok3, err := mgr.GetToken(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if tok3 != "token-2" {
		t.Fatalf("expected token-2, got %q", tok3)
	}
	if atomic.LoadInt32(&fetchCount) != 2 {
		t.Fatalf("expected fetchCount to be 2, got %d", fetchCount)
	}
}

func TestCircuitBreaker_StateTransitions(t *testing.T) {
	cb := NewCircuitBreaker(CircuitBreakerConfig{
		Enabled:          true,
		FailureThreshold: 2,
		ResetTimeout:     50 * time.Millisecond,
		HalfOpenMaxCalls: 1,
	})

	if cb.State() != StateClosed {
		t.Fatalf("expected StateClosed, got %s", cb.State())
	}
	if err := cb.Allow(); err != nil {
		t.Fatalf("expected Allow() in closed state, got: %v", err)
	}

	// First failure: remains closed
	cb.RecordFailure()
	if cb.State() != StateClosed {
		t.Fatalf("expected StateClosed after 1 failure, got %s", cb.State())
	}

	// Second failure: trips to Open
	cb.RecordFailure()
	if cb.State() != StateOpen {
		t.Fatalf("expected StateOpen after 2 failures, got %s", cb.State())
	}

	// While open: calls are blocked
	if err := cb.Allow(); err != ErrCircuitOpen {
		t.Fatalf("expected ErrCircuitOpen, got: %v", err)
	}

	// Wait for reset timeout
	time.Sleep(60 * time.Millisecond)

	// Now should transition to HalfOpen
	if err := cb.Allow(); err != nil {
		t.Fatalf("expected Allow() in half-open probe, got: %v", err)
	}
	if cb.State() != StateHalfOpen {
		t.Fatalf("expected StateHalfOpen, got %s", cb.State())
	}

	// Successful probe closes the circuit
	cb.RecordSuccess()
	if cb.State() != StateClosed {
		t.Fatalf("expected StateClosed after probe success, got %s", cb.State())
	}
}

func TestClient_CircuitBreakerTripping(t *testing.T) {
	var shouldFail atomic.Bool
	shouldFail.Store(true)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if shouldFail.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"recovered"}`))
	}))
	defer server.Close()

	c := New(Config{
		BaseURL: server.URL,
		Timeout: 2 * time.Second,
		CircuitBreaker: CircuitBreakerConfig{
			Enabled:          true,
			FailureThreshold: 2,
			ResetTimeout:     50 * time.Millisecond,
			HalfOpenMaxCalls: 1,
		},
	})

	ctx := context.Background()

	// 2 consecutive 500s trip the breaker
	for i := 0; i < 2; i++ {
		req, _ := http.NewRequest(http.MethodGet, server.URL+"/test", nil)
		resp, err := c.Do(ctx, req)
		if err != nil {
			t.Fatalf("unexpected transport error: %v", err)
		}
		_ = resp.Body.Close()
	}

	// 3rd call must fast-fail via ErrCircuitOpen without hitting server
	req, _ := http.NewRequest(http.MethodGet, server.URL+"/test", nil)
	_, err := c.Do(ctx, req)
	if err != ErrCircuitOpen {
		t.Fatalf("expected ErrCircuitOpen, got: %v", err)
	}

	// Wait for reset timeout, make server succeed
	time.Sleep(60 * time.Millisecond)
	shouldFail.Store(false)

	// Probe succeeds
	req, _ = http.NewRequest(http.MethodGet, server.URL+"/test", nil)
	resp, err := c.Do(ctx, req)
	if err != nil {
		t.Fatalf("expected probe call to succeed, got: %v", err)
	}
	_ = resp.Body.Close()

	if c.CircuitBreaker().State() != StateClosed {
		t.Fatalf("expected circuit breaker to recover to Closed, got %s", c.CircuitBreaker().State())
	}
}
