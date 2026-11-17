// Package cache provides a typed, read-through cache for repository decorators.
package cache

import (
	"context"
	"encoding/json"
	"time"

	"go-bootstrap/internal/system/platform/cache/memory"
	"go-bootstrap/internal/system/platform/cache/redis"
)

type Cache[V any] interface {
	Get(ctx context.Context, key string) (V, bool)
	Set(ctx context.Context, key string, value V, ttl time.Duration)
	Delete(ctx context.Context, key string)
}

func NewCache[V any](redisClient redis.KVClient, keyPrefix string, memoryEnabled bool, memoryDefaultTTL time.Duration, memoryMaxEntries int) Cache[V] {
	if redisClient != nil {
		return &redisCache[V]{client: redisClient, keyPrefix: keyPrefix}
	}
	if memoryEnabled {
		return &memoryCache[V]{store: memory.NewStore[string, V](memoryDefaultTTL, memoryMaxEntries)}
	}
	return noopCache[V]{}
}

// ===== Redis-backed =====

type redisCache[V any] struct {
	client    redis.KVClient
	keyPrefix string
}

func (c *redisCache[V]) Get(ctx context.Context, key string) (V, bool) {
	var zero V
	raw, err := c.client.Get(ctx, c.keyPrefix+key)
	if err != nil {
		return zero, false
	}
	var value V
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return zero, false
	}
	return value, true
}

func (c *redisCache[V]) Set(ctx context.Context, key string, value V, ttl time.Duration) {
	raw, err := json.Marshal(value)
	if err != nil {
		return
	}
	_ = c.client.SetWithTTL(ctx, c.keyPrefix+key, string(raw), ttl)
}

func (c *redisCache[V]) Delete(ctx context.Context, key string) {
	_ = c.client.Delete(ctx, c.keyPrefix+key)
}

// ===== In-memory =====

type memoryCache[V any] struct {
	store *memory.Store[string, V]
}

func (c *memoryCache[V]) Get(_ context.Context, key string) (V, bool) {
	return c.store.Get(key)
}

func (c *memoryCache[V]) Set(_ context.Context, key string, value V, ttl time.Duration) {
	c.store.Set(key, value, ttl)
}

func (c *memoryCache[V]) Delete(_ context.Context, key string) {
	c.store.Delete(key)
}

// ===== No-op fallback =====

type noopCache[V any] struct{}

func (noopCache[V]) Get(_ context.Context, _ string) (V, bool) {
	var zero V
	return zero, false
}
func (noopCache[V]) Set(_ context.Context, _ string, _ V, _ time.Duration) {}
func (noopCache[V]) Delete(_ context.Context, _ string)                    {}
