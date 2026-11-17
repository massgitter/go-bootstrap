package application

import (
	"context"
	"fmt"
	"sync"

	"go-bootstrap/internal/modules/item/domain"
)

type memoryRepository struct {
	mu     sync.Mutex
	items  map[string]domain.Item
	nextID int
}

func newMemoryRepository() *memoryRepository {
	return &memoryRepository{
		items:  make(map[string]domain.Item),
		nextID: 1,
	}
}

func (m *memoryRepository) Create(_ context.Context, item domain.Item) (domain.Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	item.ID = fmt.Sprintf("item-%d", m.nextID)
	m.nextID++
	m.items[item.ID] = item
	return item, nil
}

func (m *memoryRepository) FindByID(_ context.Context, id string) (domain.Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	item, ok := m.items[id]
	if !ok {
		return domain.Item{}, nil
	}
	return item, nil
}

func (m *memoryRepository) FindPage(_ context.Context, offset, limit int) ([]domain.Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var all []domain.Item
	for _, it := range m.items {
		all = append(all, it)
	}

	if offset >= len(all) {
		return []domain.Item{}, nil
	}
	end := offset + limit
	if end > len(all) {
		end = len(all)
	}
	return all[offset:end], nil
}

func (m *memoryRepository) Count(_ context.Context) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	return int64(len(m.items)), nil
}

func (m *memoryRepository) UpdateWithVersion(_ context.Context, item domain.Item, expectedVersion int) (domain.Item, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	current, ok := m.items[item.ID]
	if !ok || current.Version != expectedVersion {
		return domain.Item{}, false, nil
	}

	item.Version = expectedVersion + 1
	m.items[item.ID] = item
	return item, true, nil
}

func (m *memoryRepository) Delete(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	delete(m.items, id)
	return nil
}
