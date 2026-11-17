package gorm

import (
	"testing"
	"time"

	"go-bootstrap/internal/modules/item/domain"
)

func TestDomainRecordMapping(t *testing.T) {
	now := time.Now().UTC()
	item := domain.Item{
		ID:          "item-123",
		Title:       "Sample Phone",
		Description: "Latest model",
		SKU:         "SKU-PH-1",
		Price:       999.99,
		Currency:    "ETB",
		Status:      domain.StatusPublished,
		Version:     2,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	record := fromDomain(item)
	if record.ID != item.ID || record.Title != item.Title || record.SKU != item.SKU || record.Price != item.Price {
		t.Fatalf("unexpected record mapping: %+v", record)
	}

	restored := toDomain(record)
	if restored.ID != item.ID || restored.Status != domain.StatusPublished || restored.Version != 2 {
		t.Fatalf("unexpected domain mapping: %+v", restored)
	}
}
