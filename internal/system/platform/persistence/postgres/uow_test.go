package postgres

import (
	"context"
	"testing"

	"gorm.io/gorm"
)

func TestUnitOfWork_NilDB(t *testing.T) {
	uow := NewUnitOfWork(nil)
	err := uow.Execute(context.Background(), func(txCtx context.Context) error {
		return nil
	})
	if err == nil {
		t.Fatal("expected error when db is nil, got nil")
	}
}

func TestWithTx_And_TxFromContext(t *testing.T) {
	ctx := context.Background()

	// Initial context has no tx
	if _, ok := TxFromContext(ctx); ok {
		t.Fatal("expected no tx in empty context")
	}

	fakeTx := &gorm.DB{}
	txCtx := WithTx(ctx, fakeTx)

	retrieved, ok := TxFromContext(txCtx)
	if !ok || retrieved != fakeTx {
		t.Fatalf("expected to retrieve fakeTx from context, got: %v (ok=%v)", retrieved, ok)
	}

	// Nil context check
	if _, ok := TxFromContext(nil); ok {
		t.Fatal("expected nil context to return false")
	}
}

func TestExtractDB(t *testing.T) {
	ctx := context.Background()

	// 1. Both nil returns nil
	if db := ExtractDB(ctx, nil); db != nil {
		t.Fatalf("expected nil when both tx and fallback are nil, got: %v", db)
	}

	// 2. Fallback DB without tx in context
	fallback := &gorm.DB{}
	res := ExtractDB(ctx, fallback)
	if res == nil {
		t.Fatal("expected fallback DB to be returned")
	}

	// 3. Tx in context takes precedence over fallback DB
	txDB := &gorm.DB{}
	txCtx := WithTx(ctx, txDB)
	resWithTx := ExtractDB(txCtx, fallback)
	if resWithTx == nil {
		t.Fatal("expected tx DB to be returned")
	}
}

func TestUnitOfWork_NestedExecution_ReusesTx(t *testing.T) {
	// When context already has an active tx, Execute simply re-runs fn with existing tx
	fakeTx := &gorm.DB{}
	txCtx := WithTx(context.Background(), fakeTx)

	uow := NewUnitOfWork(nil) // DB is nil, but because tx is already present, it shouldn't fail on Begin()
	called := false
	err := uow.Execute(txCtx, func(nestedCtx context.Context) error {
		called = true
		retrieved, ok := TxFromContext(nestedCtx)
		if !ok || retrieved != fakeTx {
			t.Fatalf("nested context did not retain parent tx")
		}
		return nil
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !called {
		t.Fatal("expected fn to be called in nested execution")
	}
}
