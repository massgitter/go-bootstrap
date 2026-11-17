package middleware

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	apperrors "go-bootstrap/internal/system/errors"
	"go-bootstrap/internal/system/platform/httpx"
)

type RateLimitStore interface {
	Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, error)
}

func RateLimit(requestsPerMinute int, store RateLimitStore) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			allowed, err := store.Allow(r.Context(), clientIP(r), requestsPerMinute, time.Minute)
			if err != nil {
				// Fail open on rate limit store outages to prevent cascading failure
				next.ServeHTTP(w, r)
				return
			}
			if !allowed {
				httpx.WriteApplicationError(w, r, apperrors.New("RATE_LIMITED", "too many requests, please slow down", http.StatusTooManyRequests, nil))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func clientIP(r *http.Request) string {
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		if first, _, ok := strings.Cut(forwarded, ","); ok {
			return strings.TrimSpace(first)
		}
		return strings.TrimSpace(forwarded)
	}
	return r.RemoteAddr
}

// ===== In-memory backend =====

type MemoryRateLimitStore struct {
	mu      sync.Mutex
	buckets map[string]*rateBucket
}

type rateBucket struct {
	count       int
	windowStart time.Time
}

func NewMemoryRateLimitStore() *MemoryRateLimitStore {
	s := &MemoryRateLimitStore{buckets: make(map[string]*rateBucket)}
	go s.cleanupLoop()
	return s
}

func (s *MemoryRateLimitStore) Allow(_ context.Context, key string, limit int, window time.Duration) (bool, error) {
	now := time.Now()

	s.mu.Lock()
	defer s.mu.Unlock()

	bucket, ok := s.buckets[key]
	if !ok || now.Sub(bucket.windowStart) >= window {
		s.buckets[key] = &rateBucket{count: 1, windowStart: now}
		return true, nil
	}
	if bucket.count >= limit {
		return false, nil
	}
	bucket.count++
	return true, nil
}

func (s *MemoryRateLimitStore) cleanupLoop() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		cutoff := time.Now().Add(-2 * time.Minute)
		s.mu.Lock()
		for ip, bucket := range s.buckets {
			if bucket.windowStart.Before(cutoff) {
				delete(s.buckets, ip)
			}
		}
		s.mu.Unlock()
	}
}

var _ RateLimitStore = (*MemoryRateLimitStore)(nil)

// ===== Redis-backed =====

type redisCounter interface {
	Increment(ctx context.Context, key string) (int64, error)
	Expire(ctx context.Context, key string, ttl time.Duration) error
}

type RedisRateLimitStore struct {
	client    redisCounter
	keyPrefix string
}

func NewRedisRateLimitStore(client redisCounter, keyPrefix string) *RedisRateLimitStore {
	return &RedisRateLimitStore{client: client, keyPrefix: keyPrefix}
}

func (s *RedisRateLimitStore) Allow(ctx context.Context, key string, limit int, window time.Duration) (bool, error) {
	count, err := s.client.Increment(ctx, s.keyPrefix+key)
	if err != nil {
		return false, err
	}
	if count == 1 {
		if err := s.client.Expire(ctx, s.keyPrefix+key, window); err != nil {
			return false, err
		}
	}
	return count <= int64(limit), nil
}

var _ RateLimitStore = (*RedisRateLimitStore)(nil)
