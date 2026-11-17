package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestMemoryRateLimit(t *testing.T) {
	store := NewMemoryRateLimitStore()
	handler := RateLimit(2, store)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// 1st request ok
	req1 := httptest.NewRequest(http.MethodGet, "/test", nil)
	req1.RemoteAddr = "192.168.1.1:1234"
	w1 := httptest.NewRecorder()
	handler.ServeHTTP(w1, req1)
	if w1.Code != http.StatusOK {
		t.Fatalf("req 1 status = %d, want 200", w1.Code)
	}

	// 2nd request ok
	req2 := httptest.NewRequest(http.MethodGet, "/test", nil)
	req2.RemoteAddr = "192.168.1.1:1234"
	w2 := httptest.NewRecorder()
	handler.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("req 2 status = %d, want 200", w2.Code)
	}

	// 3rd request rate limited
	req3 := httptest.NewRequest(http.MethodGet, "/test", nil)
	req3.RemoteAddr = "192.168.1.1:1234"
	w3 := httptest.NewRecorder()
	handler.ServeHTTP(w3, req3)
	if w3.Code != http.StatusTooManyRequests {
		t.Fatalf("req 3 status = %d, want 429", w3.Code)
	}
}

type fakeRedisCounter struct {
	count int64
}

func (f *fakeRedisCounter) Increment(_ context.Context, _ string) (int64, error) {
	f.count++
	return f.count, nil
}

func (f *fakeRedisCounter) Expire(_ context.Context, _ string, _ time.Duration) error {
	return nil
}

func TestRedisRateLimit(t *testing.T) {
	fake := &fakeRedisCounter{}
	store := NewRedisRateLimitStore(fake, "rl:")

	allowed, err := store.Allow(context.Background(), "user1", 2, time.Minute)
	if err != nil || !allowed {
		t.Fatalf("expected allowed, err=%v", err)
	}

	allowed, err = store.Allow(context.Background(), "user1", 2, time.Minute)
	if err != nil || !allowed {
		t.Fatalf("expected allowed 2nd, err=%v", err)
	}

	allowed, err = store.Allow(context.Background(), "user1", 2, time.Minute)
	if err != nil || allowed {
		t.Fatalf("expected rate limited on 3rd, allowed=%v, err=%v", allowed, err)
	}
}
