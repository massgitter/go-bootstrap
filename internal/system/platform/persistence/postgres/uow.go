// Package postgres provides PostgreSQL connection management, pooling, and transaction lifecycle abstractions.
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"gorm.io/gorm"
)

// txContextKey is the private context key used to store the active transaction.
type txContextKey struct{}

// UnitOfWork defines the interface for running operations within an ACID transaction.
// Application use cases receive this interface and execute transactional boundaries
// without any direct coupling to database drivers or ORMs.
type UnitOfWork interface {
	Execute(ctx context.Context, fn func(txCtx context.Context) error, opts ...*sql.TxOptions) error
}

// WithTx stores an active *gorm.DB transaction into the context.
func WithTx(ctx context.Context, tx *gorm.DB) context.Context {
	return context.WithValue(ctx, txContextKey{}, tx)
}

// TxFromContext retrieves an active transaction from the context if present.
func TxFromContext(ctx context.Context) (*gorm.DB, bool) {
	if ctx == nil {
		return nil, false
	}
	tx, ok := ctx.Value(txContextKey{}).(*gorm.DB)
	return tx, ok && tx != nil
}

// ExtractDB returns the active transaction from ctx if present;
// otherwise it returns fallbackDB. If the DB instance is fully initialized,
// it is bound to ctx via WithContext(ctx).
func ExtractDB(ctx context.Context, fallbackDB *gorm.DB) *gorm.DB {
	target := fallbackDB
	if tx, ok := TxFromContext(ctx); ok {
		target = tx
	}
	if target == nil {
		return nil
	}
	if ctx != nil && target.Config != nil && target.Statement != nil {
		return target.WithContext(ctx)
	}
	return target
}

// GormUnitOfWork implements UnitOfWork using GORM.
type GormUnitOfWork struct {
	db *gorm.DB
}

// NewUnitOfWork creates a new GormUnitOfWork backed by db.
func NewUnitOfWork(db *gorm.DB) *GormUnitOfWork {
	return &GormUnitOfWork{db: db}
}

// Execute runs fn inside a database transaction.
// If fn returns an error, the transaction is rolled back and the error is returned.
// If fn panics, the transaction is rolled back and the panic is re-thrown.
// If an active transaction already exists in ctx (nested invocation), fn is executed
// within that existing transaction to prevent nested transaction collisions.
func (u *GormUnitOfWork) Execute(ctx context.Context, fn func(txCtx context.Context) error, opts ...*sql.TxOptions) error {
	// Nested transaction support: join existing transaction if already present
	if _, ok := TxFromContext(ctx); ok {
		return fn(ctx)
	}

	if u.db == nil {
		return errors.New("unit of work: underlying gorm db is nil")
	}

	var txOpts *sql.TxOptions
	if len(opts) > 0 {
		txOpts = opts[0]
	}

	tx := u.db.WithContext(ctx).Begin(txOpts)
	if tx.Error != nil {
		return fmt.Errorf("unit of work: begin transaction: %w", tx.Error)
	}

	defer func() {
		if r := recover(); r != nil {
			_ = tx.Rollback()
			panic(r)
		}
	}()

	txCtx := WithTx(ctx, tx)
	if err := fn(txCtx); err != nil {
		if rbErr := tx.Rollback().Error; rbErr != nil && !errors.Is(rbErr, gorm.ErrInvalidTransaction) {
			return fmt.Errorf("unit of work: rollback failed (%v) after error: %w", rbErr, err)
		}
		return err
	}

	if err := tx.Commit().Error; err != nil {
		return fmt.Errorf("unit of work: commit failed: %w", err)
	}

	return nil
}

// Ensure compile-time interface satisfaction.
var _ UnitOfWork = (*GormUnitOfWork)(nil)
