package postgres

import (
	"context"
	"testing"

	"go-bootstrap/internal/system/config"
	"go-bootstrap/internal/system/platform/crypto"
)

func TestHealthCheckerNil(t *testing.T) {
	checker := NewHealthChecker(nil)
	if checker.Name() != "postgres" {
		t.Fatalf("expected name 'postgres', got %q", checker.Name())
	}
	if err := checker.Check(context.Background()); err == nil {
		t.Fatal("expected error on nil db check, got nil")
	}
}

func TestCloseNil(t *testing.T) {
	if err := Close(nil); err != nil {
		t.Fatalf("expected nil error closing nil db, got: %v", err)
	}
}

func TestBuildPostgresDSN(t *testing.T) {
	key := "01234567890123456789012345678901"
	iv := "012345678901"

	// Plaintext config
	cfg := config.PostgresConfig{
		Host:     "localhost",
		Port:     5432,
		User:     "pguser",
		Password: "pgpassword",
		Database: "superapp_db",
		SSLMode:  "disable",
	}
	dsn, err := BuildPostgresDSN(cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	expected := "host=localhost port=5432 user=pguser password=pgpassword dbname=superapp_db sslmode=disable"
	if dsn != expected {
		t.Fatalf("expected %q, got %q", expected, dsn)
	}

	// Encrypted basic auth
	encrypted, err := crypto.EncodeEncryptedBasicAuth("vaultuser", "vaultpass123", key, iv)
	if err != nil {
		t.Fatalf("encode failed: %v", err)
	}
	encCfg := config.PostgresConfig{
		Host:               "pg-cluster",
		Port:               5433,
		Database:           "cards_db",
		SSLMode:            "require",
		Options:            "connect_timeout=10",
		EncryptedBasicAuth: encrypted,
	}

	encDSN, err := BuildPostgresDSN(encCfg, key, iv)
	if err != nil {
		t.Fatalf("BuildPostgresDSN with encrypted auth failed: %v", err)
	}
	expectedEnc := "host=pg-cluster port=5433 user=vaultuser password=vaultpass123 dbname=cards_db sslmode=require connect_timeout=10"
	if encDSN != expectedEnc {
		t.Fatalf("expected %q, got %q", expectedEnc, encDSN)
	}

	// URI with [PG_DB] template replacement (superap-cards-ms style)
	uriCfg := config.PostgresConfig{
		URI:      "postgresql://pgadmin:pgsecret@10.10.10.1:5432/[PG_DB]?sslmode=disable",
		Database: "mastercard_prod_db",
	}
	uriDSN, err := BuildPostgresDSN(uriCfg)
	if err != nil {
		t.Fatalf("BuildPostgresDSN with URI failed: %v", err)
	}
	expectedURI := "postgresql://pgadmin:pgsecret@10.10.10.1:5432/mastercard_prod_db?sslmode=disable"
	if uriDSN != expectedURI {
		t.Fatalf("expected %q, got %q", expectedURI, uriDSN)
	}
}
