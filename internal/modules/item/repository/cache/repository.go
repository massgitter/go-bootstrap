package cache

import (
	"context"
	"fmt"
	"time"

	"go-bootstrap/internal/modules/item/application"
	"go-bootstrap/internal/modules/item/domain"
	platformcache "go-bootstrap/internal/system/platform/cache"
)

type ItemRepository struct {
	repo      application.Repository
	entities  platformcache.Cache[domain.Item]
	pages     platformcache.Cache[[]domain.Item]
	counts    platformcache.Cache[int64]
	entityTTL time.Duration
	listTTL   time.Duration
}

func NewItemRepository(
	repo application.Repository,
	entities platformcache.Cache[domain.Item],
	pages platformcache.Cache[[]domain.Item],
	counts platformcache.Cache[int64],
	entityTTL, listTTL time.Duration,
) *ItemRepository {
	return &ItemRepository{
		repo:      repo,
		entities:  entities,
		pages:     pages,
		counts:    counts,
		entityTTL: entityTTL,
		listTTL:   listTTL,
	}
}

func (r *ItemRepository) Create(ctx context.Context, item domain.Item) (domain.Item, error) {
	saved, err := r.repo.Create(ctx, item)
	if err != nil {
		return domain.Item{}, err
	}
	r.entities.Set(ctx, saved.ID, saved.Clone(), r.entityTTL)
	return saved, nil
}

func (r *ItemRepository) FindByID(ctx context.Context, id string) (domain.Item, error) {
	if cached, ok := r.entities.Get(ctx, id); ok {
		return cached.Clone(), nil
	}

	item, err := r.repo.FindByID(ctx, id)
	if err != nil {
		return domain.Item{}, err
	}
	if item.ID != "" {
		r.entities.Set(ctx, item.ID, item.Clone(), r.entityTTL)
	}
	return item, nil
}

func (r *ItemRepository) FindPage(ctx context.Context, offset, limit int) ([]domain.Item, error) {
	key := fmt.Sprintf("offset=%d|limit=%d", offset, limit)
	if cached, ok := r.pages.Get(ctx, key); ok {
		res := make([]domain.Item, len(cached))
		for i, v := range cached {
			res[i] = v.Clone()
		}
		return res, nil
	}

	items, err := r.repo.FindPage(ctx, offset, limit)
	if err != nil {
		return nil, err
	}

	cloned := make([]domain.Item, len(items))
	for i, v := range items {
		cloned[i] = v.Clone()
	}
	r.pages.Set(ctx, key, cloned, r.listTTL)
	return items, nil
}

func (r *ItemRepository) Count(ctx context.Context) (int64, error) {
	key := "total_count"
	if cached, ok := r.counts.Get(ctx, key); ok {
		return cached, nil
	}

	count, err := r.repo.Count(ctx)
	if err != nil {
		return 0, err
	}
	r.counts.Set(ctx, key, count, r.listTTL)
	return count, nil
}

func (r *ItemRepository) UpdateWithVersion(ctx context.Context, item domain.Item, expectedVersion int) (domain.Item, bool, error) {
	saved, ok, err := r.repo.UpdateWithVersion(ctx, item, expectedVersion)
	if err != nil {
		return domain.Item{}, false, err
	}
	if !ok {
		return domain.Item{}, false, nil
	}
	r.entities.Set(ctx, saved.ID, saved.Clone(), r.entityTTL)
	return saved, true, nil
}

func (r *ItemRepository) Delete(ctx context.Context, id string) error {
	if err := r.repo.Delete(ctx, id); err != nil {
		return err
	}
	r.entities.Delete(ctx, id)
	return nil
}
