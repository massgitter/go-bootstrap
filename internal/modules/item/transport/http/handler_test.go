package http

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"go-bootstrap/internal/modules/item/application"
	"go-bootstrap/internal/modules/item/domain"
	platformcache "go-bootstrap/internal/system/platform/cache"
	"go-bootstrap/internal/system/platform/httpx/middleware"
)

type fakeItemService struct {
	item domain.Item
}

func (f *fakeItemService) Create(_ context.Context, _ application.Actor, cmd application.CreateCommand) (domain.Item, error) {
	f.item = domain.Item{
		ID:          "item-123",
		Title:       cmd.Title,
		Description: cmd.Description,
		SKU:         cmd.SKU,
		Price:       cmd.Price,
		Currency:    cmd.Currency,
		Status:      domain.StatusDraft,
		Version:     1,
		CreatedAt:   time.Now(),
		UpdatedAt:   time.Now(),
	}
	return f.item, nil
}

func (f *fakeItemService) GetByID(_ context.Context, id string) (domain.Item, error) {
	if f.item.ID == id {
		return f.item, nil
	}
	return domain.Item{}, nil
}

func (f *fakeItemService) List(_ context.Context, _, _ int) ([]domain.Item, int64, error) {
	if f.item.ID != "" {
		return []domain.Item{f.item}, 1, nil
	}
	return []domain.Item{}, 0, nil
}

func (f *fakeItemService) Update(_ context.Context, id string, _ application.Actor, cmd application.UpdateCommand) (domain.Item, error) {
	if cmd.Title != nil {
		f.item.Title = *cmd.Title
	}
	f.item.Version++
	return f.item, nil
}

func (f *fakeItemService) TransitionStatus(_ context.Context, id string, _ application.Actor, target domain.ItemStatus) (domain.Item, error) {
	f.item.Status = target
	f.item.Version++
	return f.item, nil
}

func (f *fakeItemService) Delete(_ context.Context, id string, _ application.Actor) error {
	f.item = domain.Item{}
	return nil
}

func TestItemHTTPHandler(t *testing.T) {
	svc := &fakeItemService{}
	revocations := platformcache.NewCache[bool](nil, "", true, time.Minute, 100)
	auth := middleware.NewAuthenticator("test-jwt-secret-min-32-characters-ok", revocations)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	handler := NewHandler(logger, svc, auth)

	router := chi.NewRouter()
	handler.RegisterRoutes(router)

	server := httptest.NewServer(router)
	defer server.Close()

	// 1. Unauthenticated POST /items should 401
	body := bytes.NewBufferString(`{"title":"Chair","sku":"SKU-1","price":100}`)
	resp, err := http.Post(server.URL+"/items", "application/json", body)
	if err != nil {
		t.Fatalf("POST failed: %v", err)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 Unauthorized, got %d", resp.StatusCode)
	}
	resp.Body.Close()

	// 2. Authenticated POST /items
	token, _, _ := auth.Issue("admin-1", "admin", time.Hour)
	req, _ := http.NewRequest(http.MethodPost, server.URL+"/items", bytes.NewBufferString(`{"title":"Chair","sku":"SKU-1","price":100}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")

	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("authenticated POST failed: %v", err)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 Created, got %d", resp.StatusCode)
	}

	var createdEnvelope struct {
		Data itemResponse `json:"data"`
	}
	json.NewDecoder(resp.Body).Decode(&createdEnvelope)
	resp.Body.Close()
	created := createdEnvelope.Data
	if created.ID != "item-123" || created.Title != "Chair" {
		t.Fatalf("unexpected created response: %+v", created)
	}

	// 3. Public GET /items
	getResp, err := http.Get(server.URL + "/items")
	if err != nil {
		t.Fatalf("GET /items failed: %v", err)
	}
	if getResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", getResp.StatusCode)
	}
	getResp.Body.Close()
}
