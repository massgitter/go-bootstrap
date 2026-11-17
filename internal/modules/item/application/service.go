// Package application holds the Item module's use cases.
package application

import (
	"context"
	"strings"
	"time"

	"go-bootstrap/internal/modules/item/domain"
	apperrors "go-bootstrap/internal/system/errors"
)

const (
	CodeItemNotFound       = "ITEM_NOT_FOUND"
	CodeInvalidTransition  = "INVALID_STATUS_TRANSITION"
	CodeVersionConflict    = "ITEM_VERSION_CONFLICT"
	CodeForbiddenOperation = "FORBIDDEN_OPERATION"

	maxUpdateAttempts = 10
)

type Actor struct {
	ID   string
	Role string
}

type Repository interface {
	Create(ctx context.Context, item domain.Item) (domain.Item, error)
	FindByID(ctx context.Context, id string) (domain.Item, error)
	FindPage(ctx context.Context, offset, limit int) ([]domain.Item, error)
	Count(ctx context.Context) (int64, error)
	UpdateWithVersion(ctx context.Context, item domain.Item, expectedVersion int) (domain.Item, bool, error)
	Delete(ctx context.Context, id string) error
}

type CreateCommand struct {
	Title       string
	Description string
	SKU         string
	Price       float64
	Currency    string
}

type UpdateCommand struct {
	Title       *string
	Description *string
	Price       *float64
	Currency    *string
}

type Service struct {
	repo Repository
	now  func() time.Time
}

func NewService(repo Repository) *Service {
	return &Service{
		repo: repo,
		now:  func() time.Time { return time.Now().UTC() },
	}
}

func (s *Service) Create(ctx context.Context, actor Actor, cmd CreateCommand) (domain.Item, error) {
	if actor.ID == "" {
		return domain.Item{}, apperrors.Unauthorized(apperrors.CodeUnauthorized, "authentication required", nil)
	}

	title := strings.TrimSpace(cmd.Title)
	if title == "" {
		return domain.Item{}, apperrors.Validation(apperrors.CodeValidation, "title is required", nil)
	}
	sku := strings.TrimSpace(cmd.SKU)
	if sku == "" {
		return domain.Item{}, apperrors.Validation(apperrors.CodeValidation, "sku is required", nil)
	}
	if cmd.Price < 0 {
		return domain.Item{}, apperrors.Validation(apperrors.CodeValidation, "price cannot be negative", nil)
	}
	currency := strings.TrimSpace(cmd.Currency)
	if currency == "" {
		currency = "ETB"
	}

	now := s.now()
	item := domain.Item{
		Title:         title,
		Description:   strings.TrimSpace(cmd.Description),
		SKU:           sku,
		Price:         cmd.Price,
		Currency:      currency,
		Status:        domain.StatusDraft,
		Version:       1,
		SchemaVersion: 1,
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	return s.repo.Create(ctx, item)
}

func (s *Service) GetByID(ctx context.Context, id string) (domain.Item, error) {
	item, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return domain.Item{}, err
	}
	if item.ID == "" {
		return domain.Item{}, apperrors.NotFound(CodeItemNotFound, "item not found", nil)
	}
	return item, nil
}

func (s *Service) List(ctx context.Context, offset, limit int) ([]domain.Item, int64, error) {
	total, err := s.repo.Count(ctx)
	if err != nil {
		return nil, 0, err
	}
	if total == 0 {
		return []domain.Item{}, 0, nil
	}
	items, err := s.repo.FindPage(ctx, offset, limit)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

func (s *Service) Update(ctx context.Context, id string, actor Actor, cmd UpdateCommand) (domain.Item, error) {
	if actor.ID == "" {
		return domain.Item{}, apperrors.Unauthorized(apperrors.CodeUnauthorized, "authentication required", nil)
	}

	for attempt := 0; attempt < maxUpdateAttempts; attempt++ {
		current, err := s.GetByID(ctx, id)
		if err != nil {
			return domain.Item{}, err
		}

		if cmd.Title != nil {
			trimmed := strings.TrimSpace(*cmd.Title)
			if trimmed == "" {
				return domain.Item{}, apperrors.Validation(apperrors.CodeValidation, "title cannot be empty", nil)
			}
			current.Title = trimmed
		}
		if cmd.Description != nil {
			current.Description = strings.TrimSpace(*cmd.Description)
		}
		if cmd.Price != nil {
			if *cmd.Price < 0 {
				return domain.Item{}, apperrors.Validation(apperrors.CodeValidation, "price cannot be negative", nil)
			}
			current.Price = *cmd.Price
		}
		if cmd.Currency != nil {
			current.Currency = strings.TrimSpace(*cmd.Currency)
		}
		current.UpdatedAt = s.now()

		updated, ok, err := s.repo.UpdateWithVersion(ctx, current, current.Version)
		if err != nil {
			return domain.Item{}, err
		}
		if ok {
			return updated, nil
		}
	}
	return domain.Item{}, apperrors.Conflict(CodeVersionConflict, "concurrent edit detected, please retry", nil)
}

func (s *Service) TransitionStatus(ctx context.Context, id string, actor Actor, target domain.ItemStatus) (domain.Item, error) {
	if actor.ID == "" {
		return domain.Item{}, apperrors.Unauthorized(apperrors.CodeUnauthorized, "authentication required", nil)
	}

	for attempt := 0; attempt < maxUpdateAttempts; attempt++ {
		current, err := s.GetByID(ctx, id)
		if err != nil {
			return domain.Item{}, err
		}

		if !domain.CanTransition(current.Status, target) {
			return domain.Item{}, apperrors.Validation(CodeInvalidTransition, "invalid status transition", nil)
		}

		current.Status = target
		current.UpdatedAt = s.now()

		updated, ok, err := s.repo.UpdateWithVersion(ctx, current, current.Version)
		if err != nil {
			return domain.Item{}, err
		}
		if ok {
			return updated, nil
		}
	}
	return domain.Item{}, apperrors.Conflict(CodeVersionConflict, "concurrent edit detected, please retry", nil)
}

func (s *Service) Delete(ctx context.Context, id string, actor Actor) error {
	if actor.ID == "" {
		return apperrors.Unauthorized(apperrors.CodeUnauthorized, "authentication required", nil)
	}
	_, err := s.GetByID(ctx, id)
	if err != nil {
		return err
	}
	return s.repo.Delete(ctx, id)
}
