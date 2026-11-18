package postgres

import (
	"database/sql"
	"testing"
	"testing/fstest"
)

func TestNewMigrator_Validation(t *testing.T) {
	mockFS := fstest.MapFS{}

	// Nil fsys
	if _, err := NewMigrator(&sql.DB{}, nil); err == nil {
		t.Fatal("expected error on nil fsys, got nil")
	}

	// Nil db
	var nilDB *sql.DB
	if _, err := NewMigrator(nilDB, mockFS); err == nil {
		t.Fatal("expected error on nil *sql.DB, got nil")
	}

	// Unsupported db type
	if _, err := NewMigrator("invalid-type", mockFS); err == nil {
		t.Fatal("expected error on unsupported db type, got nil")
	}
}

func TestMigrator_LoadMigrations(t *testing.T) {
	mockFS := fstest.MapFS{
		"000002_add_index.up.sql":           &fstest.MapFile{Data: []byte("CREATE INDEX idx_title ON items(title);")},
		"000001_create_items.up.sql":        &fstest.MapFile{Data: []byte("CREATE TABLE items (id text);")},
		"000001_create_items.down.sql":      &fstest.MapFile{Data: []byte("DROP TABLE items;")},
		"000002_add_index.down.sql":         &fstest.MapFile{Data: []byte("DROP INDEX idx_title;")},
		"README.md":                         &fstest.MapFile{Data: []byte("# Migrations")},
		"nested/000003_add_column.up.sql":   &fstest.MapFile{Data: []byte("ALTER TABLE items ADD col text;")},
		"nested/000003_add_column.down.sql": &fstest.MapFile{Data: []byte("ALTER TABLE items DROP col;")},
	}

	m := &Migrator{fsys: mockFS}

	upMigrations, err := m.loadMigrations("up")
	if err != nil {
		t.Fatalf("load up migrations failed: %v", err)
	}

	if len(upMigrations) != 3 {
		t.Fatalf("expected 3 up migrations, got %d", len(upMigrations))
	}

	// Verify ascending sort
	expectedUpOrder := []string{
		"000001_create_items",
		"000002_add_index",
		"000003_add_column",
	}
	for i, expected := range expectedUpOrder {
		if upMigrations[i].Version != expected {
			t.Errorf("expected up migration [%d] to be %q, got %q", i, expected, upMigrations[i].Version)
		}
		if upMigrations[i].Direction != "up" {
			t.Errorf("expected direction 'up', got %q", upMigrations[i].Direction)
		}
	}

	downMigrations, err := m.loadMigrations("down")
	if err != nil {
		t.Fatalf("load down migrations failed: %v", err)
	}

	if len(downMigrations) != 3 {
		t.Fatalf("expected 3 down migrations, got %d", len(downMigrations))
	}
	expectedDownOrder := []string{
		"000001_create_items",
		"000002_add_index",
		"000003_add_column",
	}
	for i, expected := range expectedDownOrder {
		if downMigrations[i].Version != expected {
			t.Errorf("expected down migration [%d] to be %q, got %q", i, expected, downMigrations[i].Version)
		}
		if downMigrations[i].Direction != "down" {
			t.Errorf("expected direction 'down', got %q", downMigrations[i].Direction)
		}
	}
}
