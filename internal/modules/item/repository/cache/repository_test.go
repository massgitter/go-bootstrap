package cache

import (
	"context"
	"testing"
	"time"

	"go-bootstrap/internal/modules/item/domain"
	platformcache "go-bootstrap/internal/system/platform/cache"
)

type fakeMemoryRepo struct {
	items map[string]domain.Item
}

func (f *fakeMemoryRepo) Create(_ context.Context, item domain.Item) (domain.Item, error) {
	f.items[item.ID] = item
	return item, nil
}

func (f *fakeMemoryRepo) FindByID(_ context.Context, id string) (domain.Item, error) {
	return f.items[id], nil
}

func (f *fakeMemoryRepo) FindPage(_ context.Context, _, _ int) ([]domain.Item, error) {
	var res []domain.Item
	for _, it := range f.items {
		res = append(res, it)
	}
	return res, nil
}

func (f *fakeMemoryRepo) Count(_ context.Context) (int64, error) {
	return int64(len(f.items)), nil
}

func (f *fakeMemoryRepo) UpdateWithVersion(_ context.Context, item domain.Item, expectedVersion int) (domain.Item, bool, error) {
	cur := f.items[item.ID]
	if cur.Version != expectedVersion {
		return domain.Item{}, false, nil
	}
	item.Version = expectedVersion + 1
	f.items[item.ID] = item
	return item, true, nil
}

func (f *fakeMemoryRepo) Delete(_ context.Context, id string) error {
	delete(f.items, id)
	return nil
}

func TestItemCacheRepository(t *testing.T) {
	ctx := context.Background()
	underlying := &fakeMemoryRepo{items: make(map[string]domain.Item)}

	entities := platformcache.NewCache[domain.Item](nil, "ent:", true, time.Minute, 100)
	pages := platformcache.NewCache[[]domain.Item](nil, "page:", true, time.Minute, 100)
	counts := platformcache.NewCache[int64](nil, "cnt:", true, time.Minute, 100)

	repo := NewItemRepository(underlying, entities, pages, counts, time.Minute, time.Minute)

	item := domain.Item{ID: "i-1", Title: "Original", Version: 1}
	saved, err := repo.Create(ctx, item)
	if err != nil || saved.ID != "i-1" {
		t.Fatalf("create failed: %v, saved: %+v", err, saved)
	}

	// Read through cache
	cached, err := repo.FindByID(ctx, "i-1")
	if err != nil || cached.Title != "Original" {
		t.Fatalf("unexpected cached item: %+v", cached)
	}

	// Update updates cache
	item.Title = "Mutated"
	updated, ok, err := repo.UpdateWithVersion(ctx, item, 1)
	if err != nil || !ok || updated.Version != 2 {
		t.Fatalf("update failed: ok=%v, updated=%+v, err=%v", ok, updated, err)
	}

	cachedUpdated, _ := repo.FindByID(ctx, "i-1")
	if cachedUpdated.Title != "Mutated" || cachedUpdated.Version != 2 {
		t.Fatalf("expected cached title 'Mutated', got %q", cachedUpdated.Title)
	}

	// Delete evicts from cache
	if err := repo.Delete(ctx, "i-1"); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	cachedAfterDel, _ := repo.FindByID(ctx, "i-1")
	if cachedAfterDel.ID != "" {
		t.Fatalf("expected deleted item from cache, got %+v", cachedAfterDel)
	}
}
