package cache

import (
	"context"
	"testing"
	"time"
)

type sampleUser struct {
	Name string `json:"name"`
	Age  int    `json:"age"`
}

func TestCacheFallback(t *testing.T) {
	ctx := context.Background()

	// 1. In-memory
	memCache := NewCache[sampleUser](nil, "test:", true, time.Minute, 100)
	memCache.Set(ctx, "user-1", sampleUser{Name: "Alice", Age: 30}, time.Minute)

	u, ok := memCache.Get(ctx, "user-1")
	if !ok || u.Name != "Alice" || u.Age != 30 {
		t.Fatalf("expected Alice 30, got %+v (ok=%v)", u, ok)
	}

	memCache.Delete(ctx, "user-1")
	_, ok = memCache.Get(ctx, "user-1")
	if ok {
		t.Fatal("expected user-1 to be deleted from cache")
	}

	// 2. Noop (disabled)
	noop := NewCache[sampleUser](nil, "", false, 0, 0)
	noop.Set(ctx, "user-2", sampleUser{Name: "Bob"}, time.Minute)
	_, ok = noop.Get(ctx, "user-2")
	if ok {
		t.Fatal("expected noop cache to always miss")
	}
}
