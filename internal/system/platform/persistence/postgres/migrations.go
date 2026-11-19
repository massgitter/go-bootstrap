package postgres

import (
	"context"
	"fmt"

	"go-bootstrap/internal/system/platform/persistence/postgres/migrations"

	"gorm.io/gorm"
)

// RunMigrations runs all pending migrations using the versioned SQL migrator and embedded migrations FS.
func RunMigrations(ctx context.Context, db *gorm.DB) ([]string, error) {
	migrator, err := NewMigrator(db, migrations.FS)
	if err != nil {
		return nil, fmt.Errorf("create migrator: %w", err)
	}

	applied, err := migrator.Up(ctx)
	if err != nil {
		return nil, fmt.Errorf("apply migrations: %w", err)
	}

	return applied, nil
}
