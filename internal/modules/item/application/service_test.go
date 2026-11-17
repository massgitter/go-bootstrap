package application

import (
	"context"
	"testing"

	"go-bootstrap/internal/modules/item/domain"
)

func TestItemServiceLifecycle(t *testing.T) {
	ctx := context.Background()
	repo := newMemoryRepository()
	svc := NewService(repo)
	actor := Actor{ID: "user-1", Role: "admin"}

	// 1. Create
	created, err := svc.Create(ctx, actor, CreateCommand{
		Title:       "Test Item",
		Description: "A great test item",
		SKU:         "SKU-100",
		Price:       49.99,
		Currency:    "USD",
	})
	if err != nil {
		t.Fatalf("create failed: %v", err)
	}
	if created.ID == "" || created.Status != domain.StatusDraft || created.Version != 1 {
		t.Fatalf("unexpected created item: %+v", created)
	}

	// 2. Get
	fetched, err := svc.GetByID(ctx, created.ID)
	if err != nil || fetched.ID != created.ID {
		t.Fatalf("get failed: %v, fetched: %+v", err, fetched)
	}

	// 3. Update
	newTitle := "Updated Title"
	updated, err := svc.Update(ctx, created.ID, actor, UpdateCommand{
		Title: &newTitle,
	})
	if err != nil {
		t.Fatalf("update failed: %v", err)
	}
	if updated.Title != newTitle || updated.Version != 2 {
		t.Fatalf("unexpected updated item: %+v", updated)
	}

	// 4. Status Transition
	published, err := svc.TransitionStatus(ctx, created.ID, actor, domain.StatusPublished)
	if err != nil {
		t.Fatalf("transition failed: %v", err)
	}
	if published.Status != domain.StatusPublished || published.Version != 3 {
		t.Fatalf("unexpected published item: %+v", published)
	}

	// 5. Invalid Status Transition (Published -> Draft should fail)
	_, err = svc.TransitionStatus(ctx, created.ID, actor, domain.StatusDraft)
	if err == nil {
		t.Fatal("expected invalid transition to fail, got nil")
	}

	// 6. List
	items, total, err := svc.List(ctx, 0, 10)
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("list failed: total=%d, len=%d, err=%v", total, len(items), err)
	}

	// 7. Delete
	if err := svc.Delete(ctx, created.ID, actor); err != nil {
		t.Fatalf("delete failed: %v", err)
	}
	_, err = svc.GetByID(ctx, created.ID)
	if err == nil {
		t.Fatal("expected item to not be found after deletion")
	}
}
