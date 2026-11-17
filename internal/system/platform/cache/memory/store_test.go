package memory

import (
	"testing"
	"time"
)

func TestMemoryStore(t *testing.T) {
	store := NewStore[string, string](time.Minute, 100)

	store.Set("key1", "val1", time.Minute)
	val, ok := store.Get("key1")
	if !ok || val != "val1" {
		t.Fatalf("expected val1, got %v (ok=%v)", val, ok)
	}

	store.Delete("key1")
	_, ok = store.Get("key1")
	if ok {
		t.Fatal("expected key1 to be deleted")
	}

	// Test max entries
	smallStore := NewStore[string, int](time.Minute, 2)
	smallStore.Set("k1", 1, time.Minute)
	smallStore.Set("k2", 2, time.Minute)
	ok = smallStore.Set("k3", 3, time.Minute)
	if ok {
		t.Fatal("expected set to fail when max entries reached")
	}
}
