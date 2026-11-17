package domain

import "testing"

func TestItemTransitions(t *testing.T) {
	if !CanTransition(StatusDraft, StatusPublished) {
		t.Fatal("expected transition Draft -> Published to be valid")
	}
	if !CanTransition(StatusPublished, StatusArchived) {
		t.Fatal("expected transition Published -> Archived to be valid")
	}
	if CanTransition(StatusArchived, StatusDraft) {
		t.Fatal("expected transition Archived -> Draft to be invalid")
	}
}
