// Package postgres provides PostgreSQL connection management, pooling, transactions, and migration runners.
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gorm.io/gorm"
)

const (
	defaultMigrationsTable = "schema_migrations"
)

// Migration represents a single versioned SQL migration file.
type Migration struct {
	Version   string
	Direction string // "up" or "down"
	Filename  string
	Content   string
}

// Migrator manages and applies versioned SQL migrations from an fs.FS filesystem
// into a PostgreSQL database with atomic per-migration transaction safety.
type Migrator struct {
	db        *sql.DB
	fsys      fs.FS
	tableName string
}

// NewMigrator creates a new SQL migrator. It accepts *sql.DB or *gorm.DB.
func NewMigrator(db any, fsys fs.FS, tableName ...string) (*Migrator, error) {
	if fsys == nil {
		return nil, errors.New("migrator: fsys filesystem must not be nil")
	}

	var rawDB *sql.DB
	switch d := db.(type) {
	case *sql.DB:
		rawDB = d
	case *gorm.DB:
		if d == nil {
			return nil, errors.New("migrator: gorm.DB is nil")
		}
		var err error
		rawDB, err = d.DB()
		if err != nil {
			return nil, fmt.Errorf("migrator: extract sql.DB from gorm: %w", err)
		}
	default:
		return nil, errors.New("migrator: unsupported database type, expected *sql.DB or *gorm.DB")
	}

	if rawDB == nil {
		return nil, errors.New("migrator: sql.DB is nil")
	}

	tbl := defaultMigrationsTable
	if len(tableName) > 0 && strings.TrimSpace(tableName[0]) != "" {
		tbl = strings.TrimSpace(tableName[0])
	}

	return &Migrator{
		db:        rawDB,
		fsys:      fsys,
		tableName: tbl,
	}, nil
}

// EnsureSchemaTable creates the schema_migrations tracking table if it does not already exist.
func (m *Migrator) EnsureSchemaTable(ctx context.Context) error {
	query := fmt.Sprintf(`
		CREATE TABLE IF NOT EXISTS %s (
			version VARCHAR(255) PRIMARY KEY,
			applied_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW()
		);
	`, m.tableName)

	_, err := m.db.ExecContext(ctx, query)
	if err != nil {
		return fmt.Errorf("migrator: create %s table: %w", m.tableName, err)
	}
	return nil
}

// AppliedVersions returns all migration versions currently recorded in the database, ordered chronologically.
func (m *Migrator) AppliedVersions(ctx context.Context) ([]string, error) {
	if err := m.EnsureSchemaTable(ctx); err != nil {
		return nil, err
	}

	query := fmt.Sprintf("SELECT version FROM %s ORDER BY version ASC;", m.tableName)
	rows, err := m.db.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("migrator: query applied migrations: %w", err)
	}
	defer rows.Close()

	var versions []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("migrator: scan migration version: %w", err)
		}
		versions = append(versions, v)
	}
	return versions, rows.Err()
}

// Up runs all pending *.up.sql migrations in ascending lexicographical order.
// Each migration runs within its own transaction. Returns the list of applied versions.
func (m *Migrator) Up(ctx context.Context) ([]string, error) {
	if err := m.EnsureSchemaTable(ctx); err != nil {
		return nil, err
	}

	appliedList, err := m.AppliedVersions(ctx)
	if err != nil {
		return nil, err
	}

	appliedMap := make(map[string]bool, len(appliedList))
	for _, v := range appliedList {
		appliedMap[v] = true
	}

	allUpMigrations, err := m.loadMigrations("up")
	if err != nil {
		return nil, err
	}

	var newlyApplied []string
	for _, mig := range allUpMigrations {
		if appliedMap[mig.Version] {
			continue
		}

		if err := m.executeMigration(ctx, mig, true); err != nil {
			return newlyApplied, fmt.Errorf("migrator: apply %s: %w", mig.Filename, err)
		}
		newlyApplied = append(newlyApplied, mig.Version)
	}

	return newlyApplied, nil
}

// Down rolls back the latest applied migrations using corresponding *.down.sql files.
// steps controls how many migrations to revert. If steps <= 0, it rolls back only 1 migration.
func (m *Migrator) Down(ctx context.Context, steps ...int) ([]string, error) {
	if err := m.EnsureSchemaTable(ctx); err != nil {
		return nil, err
	}

	applied, err := m.AppliedVersions(ctx)
	if err != nil {
		return nil, err
	}
	if len(applied) == 0 {
		return nil, nil
	}

	numSteps := 1
	if len(steps) > 0 && steps[0] > 0 {
		numSteps = steps[0]
	}
	if numSteps > len(applied) {
		numSteps = len(applied)
	}

	allDownMigrations, err := m.loadMigrations("down")
	if err != nil {
		return nil, err
	}

	downMap := make(map[string]Migration, len(allDownMigrations))
	for _, dm := range allDownMigrations {
		downMap[dm.Version] = dm
	}

	var rolledBack []string
	// Rollback in reverse chronological order
	for i := len(applied) - 1; i >= len(applied)-numSteps; i-- {
		version := applied[i]
		downMig, exists := downMap[version]
		if !exists {
			return rolledBack, fmt.Errorf("migrator: missing down migration for version %q", version)
		}

		if err := m.executeMigration(ctx, downMig, false); err != nil {
			return rolledBack, fmt.Errorf("migrator: rollback %s: %w", downMig.Filename, err)
		}
		rolledBack = append(rolledBack, version)
	}

	return rolledBack, nil
}

func (m *Migrator) executeMigration(ctx context.Context, mig Migration, isUp bool) error {
	tx, err := m.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}

	defer func() {
		if r := recover(); r != nil {
			_ = tx.Rollback()
			panic(r)
		}
	}()

	// Execute migration SQL body
	if strings.TrimSpace(mig.Content) != "" {
		if _, err := tx.ExecContext(ctx, mig.Content); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("exec sql: %w", err)
		}
	}

	// Update schema_migrations table
	if isUp {
		insertQuery := fmt.Sprintf("INSERT INTO %s (version, applied_at) VALUES ($1, $2);", m.tableName)
		if _, err := tx.ExecContext(ctx, insertQuery, mig.Version, time.Now().UTC()); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration: %w", err)
		}
	} else {
		deleteQuery := fmt.Sprintf("DELETE FROM %s WHERE version = $1;", m.tableName)
		if _, err := tx.ExecContext(ctx, deleteQuery, mig.Version); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("delete migration record: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit migration transaction: %w", err)
	}

	return nil
}

func (m *Migrator) loadMigrations(direction string) ([]Migration, error) {
	var migrations []Migration

	err := fs.WalkDir(m.fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}

		filename := d.Name()
		suffix := "." + direction + ".sql"
		if !strings.HasSuffix(filename, suffix) {
			return nil
		}

		version := strings.TrimSuffix(filename, suffix)
		data, err := fs.ReadFile(m.fsys, path)
		if err != nil {
			return fmt.Errorf("read migration file %s: %w", path, err)
		}

		migrations = append(migrations, Migration{
			Version:   version,
			Direction: direction,
			Filename:  filepath.Base(path),
			Content:   string(data),
		})
		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("walk migrations filesystem: %w", err)
	}

	sort.Slice(migrations, func(i, j int) bool {
		return migrations[i].Version < migrations[j].Version
	})

	return migrations, nil
}
