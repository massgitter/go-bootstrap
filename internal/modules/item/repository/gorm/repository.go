package gorm

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"go-bootstrap/internal/modules/item/application"
	"go-bootstrap/internal/modules/item/domain"
	"go-bootstrap/internal/system/platform/persistence/postgres"
)

// ItemRecord is the PostgreSQL table schema managed by GORM.
// Notice that database column and serialization concerns live here, completely
// decoupled from the pure domain.Item aggregate.
type ItemRecord struct {
	ID          string    `gorm:"primaryKey;type:varchar(64)"`
	Title       string    `gorm:"type:varchar(255);not null"`
	Description string    `gorm:"type:text"`
	SKU         string    `gorm:"type:varchar(64);uniqueIndex;not null"`
	Price       float64   `gorm:"type:numeric(12,2);not null"`
	Currency    string    `gorm:"type:varchar(3);not null"`
	Status      string    `gorm:"type:varchar(32);index;not null"`
	Version     int       `gorm:"not null;default:1"`
	CreatedAt   time.Time `gorm:"not null"`
	UpdatedAt   time.Time `gorm:"not null"`
}

func (ItemRecord) TableName() string {
	return "items"
}

// ItemRepository implements application.Repository using GORM/PostgreSQL.
type ItemRepository struct {
	db *gorm.DB
}

func NewItemRepository(db *gorm.DB) *ItemRepository {
	return &ItemRepository{db: db}
}

// getDB returns the active transaction from context if in a UnitOfWork, or the root db pool.
func (r *ItemRepository) getDB(ctx context.Context) *gorm.DB {
	return postgres.ExtractDB(ctx, r.db)
}

// AutoMigrate applies schema migrations for this repository.
func (r *ItemRepository) AutoMigrate(ctx context.Context) error {
	return r.getDB(ctx).AutoMigrate(&ItemRecord{})
}

func (r *ItemRepository) Create(ctx context.Context, item domain.Item) (domain.Item, error) {
	record := fromDomain(item)
	if record.CreatedAt.IsZero() {
		record.CreatedAt = time.Now().UTC()
	}
	record.UpdatedAt = record.CreatedAt

	if err := r.getDB(ctx).Create(&record).Error; err != nil {
		return domain.Item{}, fmt.Errorf("create item record: %w", err)
	}

	return toDomain(record), nil
}

func (r *ItemRepository) FindByID(ctx context.Context, id string) (domain.Item, error) {
	var record ItemRecord
	err := r.getDB(ctx).First(&record, "id = ?", id).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return domain.Item{}, nil
		}
		return domain.Item{}, fmt.Errorf("find item record by id: %w", err)
	}
	return toDomain(record), nil
}

func (r *ItemRepository) FindPage(ctx context.Context, offset, limit int) ([]domain.Item, error) {
	var records []ItemRecord
	query := r.getDB(ctx).Order("created_at DESC")
	if offset > 0 {
		query = query.Offset(offset)
	}
	if limit > 0 {
		query = query.Limit(limit)
	}

	if err := query.Find(&records).Error; err != nil {
		return nil, fmt.Errorf("find items page: %w", err)
	}

	items := make([]domain.Item, len(records))
	for i, rec := range records {
		items[i] = toDomain(rec)
	}
	return items, nil
}

func (r *ItemRepository) Count(ctx context.Context) (int64, error) {
	var total int64
	if err := r.getDB(ctx).Model(&ItemRecord{}).Count(&total).Error; err != nil {
		return 0, fmt.Errorf("count item records: %w", err)
	}
	return total, nil
}

func (r *ItemRepository) UpdateWithVersion(ctx context.Context, item domain.Item, expectedVersion int) (domain.Item, bool, error) {
	record := fromDomain(item)
	record.Version = expectedVersion + 1
	record.UpdatedAt = time.Now().UTC()

	result := r.getDB(ctx).
		Model(&ItemRecord{}).
		Where("id = ? AND version = ?", item.ID, expectedVersion).
		Updates(map[string]any{
			"title":       record.Title,
			"description": record.Description,
			"price":       record.Price,
			"currency":    record.Currency,
			"status":      record.Status,
			"version":     record.Version,
			"updated_at":  record.UpdatedAt,
		})

	if result.Error != nil {
		return domain.Item{}, false, fmt.Errorf("update item with version: %w", result.Error)
	}

	if result.RowsAffected == 0 {
		return domain.Item{}, false, nil
	}

	return toDomain(record), true, nil
}

func (r *ItemRepository) Delete(ctx context.Context, id string) error {
	if err := r.getDB(ctx).Delete(&ItemRecord{}, "id = ?", id).Error; err != nil {
		return fmt.Errorf("delete item record: %w", err)
	}
	return nil
}

func fromDomain(item domain.Item) ItemRecord {
	return ItemRecord{
		ID:          item.ID,
		Title:       item.Title,
		Description: item.Description,
		SKU:         item.SKU,
		Price:       item.Price,
		Currency:    item.Currency,
		Status:      string(item.Status),
		Version:     item.Version,
		CreatedAt:   item.CreatedAt,
		UpdatedAt:   item.UpdatedAt,
	}
}

func toDomain(rec ItemRecord) domain.Item {
	return domain.Item{
		ID:          rec.ID,
		Title:       rec.Title,
		Description: rec.Description,
		SKU:         rec.SKU,
		Price:       rec.Price,
		Currency:    rec.Currency,
		Status:      domain.ItemStatus(rec.Status),
		Version:     rec.Version,
		CreatedAt:   rec.CreatedAt,
		UpdatedAt:   rec.UpdatedAt,
	}
}

// Compile-time check verifying that ItemRepository implements application.Repository.
var _ application.Repository = (*ItemRepository)(nil)
