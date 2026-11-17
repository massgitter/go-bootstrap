// Package http is the Item module's HTTP transport layer.
package http

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"go-bootstrap/internal/modules/item/application"
	"go-bootstrap/internal/modules/item/domain"
	apperrors "go-bootstrap/internal/system/errors"
	"go-bootstrap/internal/system/platform/httpx"
	"go-bootstrap/internal/system/platform/httpx/middleware"
)

type Service interface {
	Create(ctx context.Context, actor application.Actor, cmd application.CreateCommand) (domain.Item, error)
	GetByID(ctx context.Context, id string) (domain.Item, error)
	List(ctx context.Context, offset, limit int) ([]domain.Item, int64, error)
	Update(ctx context.Context, id string, actor application.Actor, cmd application.UpdateCommand) (domain.Item, error)
	TransitionStatus(ctx context.Context, id string, actor application.Actor, target domain.ItemStatus) (domain.Item, error)
	Delete(ctx context.Context, id string, actor application.Actor) error
}

type Handler struct {
	logger        *slog.Logger
	service       Service
	authenticator *middleware.Authenticator
}

func NewHandler(logger *slog.Logger, service Service, authenticator *middleware.Authenticator) *Handler {
	return &Handler{logger: logger, service: service, authenticator: authenticator}
}

func (h *Handler) RegisterRoutes(router chi.Router) {
	// Public routes
	router.Get("/items", h.list)
	router.Get("/items/{id}", h.getByID)

	// Authenticated routes
	router.Group(func(r chi.Router) {
		r.Use(h.authenticator.RequireIdentity())

		r.Post("/items", h.create)
		r.Patch("/items/{id}", h.update)
		r.Post("/items/{id}/publish", h.publish)
		r.Post("/items/{id}/archive", h.archive)
		r.Delete("/items/{id}", h.delete)
	})
}

// ===== DTOs =====

type itemResponse struct {
	ID          string    `json:"id"`
	Title       string    `json:"title"`
	Description string    `json:"description,omitempty"`
	SKU         string    `json:"sku"`
	Price       float64   `json:"price"`
	Currency    string    `json:"currency"`
	Status      string    `json:"status"`
	Version     int       `json:"version"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func toItemResponse(i domain.Item) itemResponse {
	return itemResponse{
		ID:          i.ID,
		Title:       i.Title,
		Description: i.Description,
		SKU:         i.SKU,
		Price:       i.Price,
		Currency:    i.Currency,
		Status:      string(i.Status),
		Version:     i.Version,
		CreatedAt:   i.CreatedAt,
		UpdatedAt:   i.UpdatedAt,
	}
}

type createItemRequest struct {
	Title       string  `json:"title"`
	Description string  `json:"description,omitempty"`
	SKU         string  `json:"sku"`
	Price       float64 `json:"price"`
	Currency    string  `json:"currency,omitempty"`
}

type updateItemRequest struct {
	Title       *string  `json:"title,omitempty"`
	Description *string  `json:"description,omitempty"`
	Price       *float64 `json:"price,omitempty"`
	Currency    *string  `json:"currency,omitempty"`
}

// ===== Handlers =====

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	pagination, err := httpx.ParsePagination(r)
	if err != nil {
		httpx.WriteApplicationError(w, r, err)
		return
	}

	items, total, err := h.service.List(r.Context(), pagination.Offset, pagination.Limit)
	if err != nil {
		httpx.WriteApplicationError(w, r, err)
		return
	}

	dtos := make([]itemResponse, len(items))
	for i, it := range items {
		dtos[i] = toItemResponse(it)
	}

	httpx.WriteJSON(w, r, http.StatusOK, httpx.PaginatedResponse[itemResponse]{
		Items:  dtos,
		Total:  total,
		Offset: pagination.Offset,
		Limit:  pagination.Limit,
	})
}

func (h *Handler) getByID(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	item, err := h.service.GetByID(r.Context(), id)
	if err != nil {
		httpx.WriteApplicationError(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, toItemResponse(item))
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	var req createItemRequest
	if err := decode(r, &req); err != nil {
		httpx.WriteApplicationError(w, r, err)
		return
	}

	actor, _ := httpx.ActorFromContext(r.Context())
	item, err := h.service.Create(r.Context(), application.Actor(actor), application.CreateCommand{
		Title:       req.Title,
		Description: req.Description,
		SKU:         req.SKU,
		Price:       req.Price,
		Currency:    req.Currency,
	})
	if err != nil {
		httpx.WriteApplicationError(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusCreated, toItemResponse(item))
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	var req updateItemRequest
	if err := decode(r, &req); err != nil {
		httpx.WriteApplicationError(w, r, err)
		return
	}

	id := chi.URLParam(r, "id")
	actor, _ := httpx.ActorFromContext(r.Context())
	item, err := h.service.Update(r.Context(), id, application.Actor(actor), application.UpdateCommand{
		Title:       req.Title,
		Description: req.Description,
		Price:       req.Price,
		Currency:    req.Currency,
	})
	if err != nil {
		httpx.WriteApplicationError(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, toItemResponse(item))
}

func (h *Handler) publish(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	actor, _ := httpx.ActorFromContext(r.Context())
	item, err := h.service.TransitionStatus(r.Context(), id, application.Actor(actor), domain.StatusPublished)
	if err != nil {
		httpx.WriteApplicationError(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, toItemResponse(item))
}

func (h *Handler) archive(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	actor, _ := httpx.ActorFromContext(r.Context())
	item, err := h.service.TransitionStatus(r.Context(), id, application.Actor(actor), domain.StatusArchived)
	if err != nil {
		httpx.WriteApplicationError(w, r, err)
		return
	}
	httpx.WriteJSON(w, r, http.StatusOK, toItemResponse(item))
}

func (h *Handler) delete(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	actor, _ := httpx.ActorFromContext(r.Context())
	if err := h.service.Delete(r.Context(), id, application.Actor(actor)); err != nil {
		httpx.WriteApplicationError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func decode(r *http.Request, target any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return apperrors.InvalidJSON(err.Error(), err)
	}
	return nil
}
