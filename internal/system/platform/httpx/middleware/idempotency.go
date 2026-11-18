// Package middleware provides HTTP middlewares for request tracing, security, rate limiting, and financial idempotency.
package middleware

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	goredis "github.com/redis/go-redis/v9"
)

// IdempotentResponse represents a cached HTTP response.
type IdempotentResponse struct {
	StatusCode int                 `json:"statusCode"`
	Headers    map[string][]string `json:"headers"`
	Body       []byte              `json:"body"`
}

// IdempotencyStore abstracts distributed locking and response caching for idempotency.
type IdempotencyStore interface {
	Lock(ctx context.Context, key string, ttl time.Duration) (bool, error)
	Get(ctx context.Context, key string) (*IdempotentResponse, bool, error)
	Save(ctx context.Context, key string, resp *IdempotentResponse, ttl time.Duration) error
	Unlock(ctx context.Context, key string) error
}

// MemoryIdempotencyStore provides an in-memory implementation of IdempotencyStore for local dev and testing.
type MemoryIdempotencyStore struct {
	mu        sync.Mutex
	locks     map[string]time.Time
	responses map[string]*cachedMemoryResponse
}

type cachedMemoryResponse struct {
	resp      *IdempotentResponse
	expiresAt time.Time
}

func NewMemoryIdempotencyStore() *MemoryIdempotencyStore {
	return &MemoryIdempotencyStore{
		locks:     make(map[string]time.Time),
		responses: make(map[string]*cachedMemoryResponse),
	}
}

func (m *MemoryIdempotencyStore) Lock(_ context.Context, key string, ttl time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now()
	if exp, exists := m.locks[key]; exists && now.Before(exp) {
		return false, nil
	}

	m.locks[key] = now.Add(ttl)
	return true, nil
}

func (m *MemoryIdempotencyStore) Get(_ context.Context, key string) (*IdempotentResponse, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	item, exists := m.responses[key]
	if !exists {
		return nil, false, nil
	}
	if time.Now().After(item.expiresAt) {
		delete(m.responses, key)
		return nil, false, nil
	}
	return item.resp, true, nil
}

func (m *MemoryIdempotencyStore) Save(_ context.Context, key string, resp *IdempotentResponse, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	delete(m.locks, key)
	m.responses[key] = &cachedMemoryResponse{
		resp:      resp,
		expiresAt: time.Now().Add(ttl),
	}
	return nil
}

func (m *MemoryIdempotencyStore) Unlock(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.locks, key)
	return nil
}

// RedisIdempotencyStore provides a Redis-backed distributed implementation.
type RedisIdempotencyStore struct {
	client *goredis.Client
	prefix string
}

func NewRedisIdempotencyStore(client *goredis.Client, keyPrefix ...string) *RedisIdempotencyStore {
	p := "idemp:"
	if len(keyPrefix) > 0 && keyPrefix[0] != "" {
		p = keyPrefix[0]
	}
	return &RedisIdempotencyStore{
		client: client,
		prefix: p,
	}
}

func (r *RedisIdempotencyStore) Lock(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	if r.client == nil {
		return false, errors.New("redis client is nil")
	}
	lockKey := r.prefix + "lock:" + key
	return r.client.SetNX(ctx, lockKey, "1", ttl).Result()
}

func (r *RedisIdempotencyStore) Get(ctx context.Context, key string) (*IdempotentResponse, bool, error) {
	if r.client == nil {
		return nil, false, errors.New("redis client is nil")
	}
	dataKey := r.prefix + "data:" + key
	data, err := r.client.Get(ctx, dataKey).Bytes()
	if err != nil {
		if errors.Is(err, goredis.Nil) {
			return nil, false, nil
		}
		return nil, false, err
	}

	var resp IdempotentResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, false, err
	}
	return &resp, true, nil
}

func (r *RedisIdempotencyStore) Save(ctx context.Context, key string, resp *IdempotentResponse, ttl time.Duration) error {
	if r.client == nil {
		return errors.New("redis client is nil")
	}
	data, err := json.Marshal(resp)
	if err != nil {
		return err
	}

	dataKey := r.prefix + "data:" + key
	lockKey := r.prefix + "lock:" + key

	pipe := r.client.TxPipeline()
	pipe.Set(ctx, dataKey, data, ttl)
	pipe.Del(ctx, lockKey)
	_, err = pipe.Exec(ctx)
	return err
}

func (r *RedisIdempotencyStore) Unlock(ctx context.Context, key string) error {
	if r.client == nil {
		return errors.New("redis client is nil")
	}
	lockKey := r.prefix + "lock:" + key
	return r.client.Del(ctx, lockKey).Err()
}

// IdempotencyConfig configures the idempotency middleware.
type IdempotencyConfig struct {
	Store         IdempotencyStore
	ResponseTTL   time.Duration // Duration to retain processed responses (default: 24h)
	LockTTL       time.Duration // Max duration for in-flight request lock (default: 30s)
	HeaderName    string        // Header name to read (default: "Idempotency-Key")
	RequireHeader bool          // If true, requests without the header return 400 Bad Request
}

type idempotencyRecorder struct {
	http.ResponseWriter
	statusCode  int
	body        bytes.Buffer
	wroteHeader bool
}

func (rec *idempotencyRecorder) WriteHeader(code int) {
	if !rec.wroteHeader {
		rec.statusCode = code
		rec.wroteHeader = true
		rec.ResponseWriter.WriteHeader(code)
	}
}

func (rec *idempotencyRecorder) Write(b []byte) (int, error) {
	if !rec.wroteHeader {
		rec.WriteHeader(http.StatusOK)
	}
	rec.body.Write(b)
	return rec.ResponseWriter.Write(b)
}

// Idempotency returns an HTTP middleware that guarantees exactly-once processing
// of financial and mutating requests using distributed locking and response replay.
func Idempotency(cfg IdempotencyConfig) func(http.Handler) http.Handler {
	if cfg.Store == nil {
		cfg.Store = NewMemoryIdempotencyStore()
	}
	if cfg.ResponseTTL <= 0 {
		cfg.ResponseTTL = 24 * time.Hour
	}
	if cfg.LockTTL <= 0 {
		cfg.LockTTL = 30 * time.Second
	}
	headerName := strings.TrimSpace(cfg.HeaderName)
	if headerName == "" {
		headerName = "Idempotency-Key"
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Idempotency applies to mutating HTTP methods (POST, PUT, PATCH, DELETE)
			if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
				next.ServeHTTP(w, r)
				return
			}

			key := strings.TrimSpace(r.Header.Get(headerName))
			if key == "" {
				// Also check X-Idempotency-Key fallback
				key = strings.TrimSpace(r.Header.Get("X-Idempotency-Key"))
			}

			if key == "" {
				if cfg.RequireHeader {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusBadRequest)
					_, _ = w.Write([]byte(`{"error":"Idempotency-Key header is required for this operation"}`))
					return
				}
				// If not required and not provided, pass through normally
				next.ServeHTTP(w, r)
				return
			}

			ctx := r.Context()

			// 1. Check if a cached response already exists
			cached, found, err := cfg.Store.Get(ctx, key)
			if err == nil && found && cached != nil {
				// Replay the cached response
				for hKey, hVals := range cached.Headers {
					for _, hVal := range hVals {
						w.Header().Add(hKey, hVal)
					}
				}
				w.Header().Set("X-Cache", "IDEMPOTENT-REPLAY")
				w.WriteHeader(cached.StatusCode)
				_, _ = w.Write(cached.Body)
				return
			}

			// 2. Acquire distributed lock for this key
			locked, err := cfg.Store.Lock(ctx, key, cfg.LockTTL)
			if err != nil || !locked {
				// Concurrent request with same key is still executing
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"error":"A request with this idempotency key is currently being processed. Please retry shortly."}`))
				return
			}

			// 3. Execute downstream handler and record response
			rec := &idempotencyRecorder{ResponseWriter: w}
			next.ServeHTTP(rec, r)

			if rec.statusCode == 0 {
				rec.statusCode = http.StatusOK
			}

			// 4. Save response if successful (or non-5xx client responses)
			// On 5xx server failures, unlock to permit client retries
			if rec.statusCode < 500 {
				respToCache := &IdempotentResponse{
					StatusCode: rec.statusCode,
					Headers:    w.Header().Clone(),
					Body:       rec.body.Bytes(),
				}
				_ = cfg.Store.Save(ctx, key, respToCache, cfg.ResponseTTL)
			} else {
				_ = cfg.Store.Unlock(ctx, key)
			}
		})
	}
}
