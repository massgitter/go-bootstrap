// Package memory is a generic, in-process, TTL-based key/value store.
// Serves as the fallback caching backend when Redis is not configured.
package memory

import (
	"sync"
	"time"
)

type Store[K comparable, V any] struct {
	mu         sync.RWMutex
	entries    map[K]entry[V]
	defaultTTL time.Duration
	maxEntries int
	now        func() time.Time
}

type entry[V any] struct {
	value     V
	expiresAt time.Time
}

func NewStore[K comparable, V any](defaultTTL time.Duration, maxEntries int) *Store[K, V] {
	return &Store[K, V]{
		entries:    make(map[K]entry[V]),
		defaultTTL: defaultTTL,
		maxEntries: maxEntries,
		now:        time.Now,
	}
}

func (s *Store[K, V]) Get(key K) (V, bool) {
	s.mu.RLock()
	item, ok := s.entries[key]
	s.mu.RUnlock()

	var zero V
	if !ok {
		return zero, false
	}

	if s.isExpired(item) {
		s.Delete(key)
		return zero, false
	}

	return item.value, true
}

func (s *Store[K, V]) Set(key K, value V, ttl time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	if ttl <= 0 {
		ttl = s.defaultTTL
	}

	if s.maxEntries > 0 && len(s.entries) >= s.maxEntries {
		if _, exists := s.entries[key]; !exists {
			return false
		}
	}

	s.entries[key] = entry[V]{
		value:     value,
		expiresAt: s.now().Add(ttl),
	}

	return true
}

func (s *Store[K, V]) Delete(key K) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.entries, key)
}

func (s *Store[K, V]) Len() int {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return len(s.entries)
}

func (s *Store[K, V]) CleanupExpired() {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	for key, item := range s.entries {
		if !item.expiresAt.IsZero() && now.After(item.expiresAt) {
			delete(s.entries, key)
		}
	}
}

func (s *Store[K, V]) isExpired(item entry[V]) bool {
	return !item.expiresAt.IsZero() && s.now().After(item.expiresAt)
}
