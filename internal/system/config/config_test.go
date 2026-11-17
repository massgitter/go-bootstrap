package config

import (
	"os"
	"testing"
	"time"
)

func TestConfigValidation(t *testing.T) {
	cfg := Config{
		ServiceName:     "test-service",
		Environment:     EnvironmentDevelopment,
		ShutdownTimeout: 5 * time.Second,
		HTTP: HTTPConfig{
			Host:                "0.0.0.0",
			Port:                8080,
			ReadTimeout:         5 * time.Second,
			WriteTimeout:        5 * time.Second,
			IdleTimeout:         30 * time.Second,
			ReadHeaderTimeout:   2 * time.Second,
			MaxRequestBodyBytes: 1024,
		},
		Mongo: MongoConfig{
			URI:            "mongodb://localhost:27017",
			Database:       "test_db",
			ConnectTimeout: 5 * time.Second,
		},
		Auth: AuthConfig{
			JWTSecret:       "a-very-secret-signing-key-for-testing",
			AccessTokenTTL:  time.Hour,
			RefreshTokenTTL: 24 * time.Hour,
		},
	}

	if err := cfg.Validate(); err != nil {
		t.Fatalf("expected valid config, got error: %v", err)
	}

	// Invalidate port
	cfg.HTTP.Port = 0
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error on invalid port 0, got nil")
	}
	cfg.HTTP.Port = 8080

	// Test Postgres validation when enabled
	cfg.Postgres = PostgresConfig{
		Enabled:  true,
		Host:     "localhost",
		Port:     5432,
		User:     "postgres",
		Database: "superapp",
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("expected valid postgres config, got: %v", err)
	}

	if dsn := cfg.Postgres.DSN(); dsn != "host=localhost port=5432 user=postgres password= dbname=superapp sslmode=disable" {
		t.Fatalf("unexpected DSN output: %s", dsn)
	}

	cfg.Postgres.Host = ""
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error on empty postgres host when enabled, got nil")
	}
}

func TestLoadDirectEnv(t *testing.T) {
	os.Setenv("SERVICE_NAME", "my-test-app")
	os.Setenv("AUTH_JWT_SECRET", "super-secret-key-1234567890123456")
	defer os.Unsetenv("SERVICE_NAME")
	defer os.Unsetenv("AUTH_JWT_SECRET")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.ServiceName != "my-test-app" {
		t.Fatalf("expected ServiceName 'my-test-app', got %q", cfg.ServiceName)
	}
}

func TestLoadMicroserviceEnvs(t *testing.T) {
	envs := map[string]string{
		"SERVICE_NAME":                "cas-service",
		"_JWTSECRET":                  "super-secret-key-1234567890123456",
		"CAS_PORT":                    "8088",
		"MONGODB_URL":                 "mongodb://mongo-cluster:27017",
		"MONGODB_DBNAME":              "cas_db",
		"MONGODB_BASICAUTH":           "deadbeef.0123456789abcdef",
		"CAS_DB":                      "cas_postgres_db",
		"POSTGRES_DATABASE_HOST":      "pg-host",
		"POSTGRES_DATABASE_PORT":      "5433",
		"POSTGRES_DATABASE_BASICAUTH": "pgcipher.pgtag",
		"DB_ENABLED":                  "true",
		"REDIS_HOST":                  "sentinel1,sentinel2",
		"REDIS_PORT":                  "26379",
		"REDIS_BASICAUTH":             "rediscipher.redistag",
		"REDIS_SENTINEL_ENABLED":      "true",
		"REDIS_ENABLED":               "true",
		"BASIC_AUTH_USERNAME":         "admin",
		"BASIC_BASICAUTH":             "authcipher.authtag",
		"PWDSecretKey":                "my32bytesecretkey01234567890123",
		"PWDiv":                       "my12byteiv12",
	}

	for k, v := range envs {
		os.Setenv(k, v)
		defer os.Unsetenv(k)
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load with microservice envs failed: %v", err)
	}

	if cfg.ServiceName != "cas-service" {
		t.Errorf("expected ServiceName 'cas-service', got %s", cfg.ServiceName)
	}
	if cfg.HTTP.Port != 8088 {
		t.Errorf("expected HTTP Port 8088, got %d", cfg.HTTP.Port)
	}
	if cfg.Mongo.URI != "mongodb://mongo-cluster:27017" {
		t.Errorf("expected Mongo URI 'mongodb://mongo-cluster:27017', got %s", cfg.Mongo.URI)
	}
	if cfg.Mongo.Database != "cas_db" {
		t.Errorf("expected Mongo Database 'cas_db', got %s", cfg.Mongo.Database)
	}
	if cfg.Mongo.EncryptedBasicAuth != "deadbeef.0123456789abcdef" {
		t.Errorf("expected Mongo EncryptedBasicAuth, got %s", cfg.Mongo.EncryptedBasicAuth)
	}
	if cfg.Postgres.Database != "cas_postgres_db" {
		t.Errorf("expected Postgres Database 'cas_postgres_db', got %s", cfg.Postgres.Database)
	}
	if cfg.Postgres.Host != "pg-host" || cfg.Postgres.Port != 5433 {
		t.Errorf("expected Postgres host:port pg-host:5433, got %s:%d", cfg.Postgres.Host, cfg.Postgres.Port)
	}
	if cfg.Postgres.EncryptedBasicAuth != "pgcipher.pgtag" {
		t.Errorf("expected Postgres EncryptedBasicAuth, got %s", cfg.Postgres.EncryptedBasicAuth)
	}
	if !cfg.Cache.Redis.SentinelEnabled {
		t.Errorf("expected Redis SentinelEnabled to be true")
	}
	if cfg.Cache.Redis.MasterName != "mymaster" {
		t.Errorf("expected Redis MasterName 'mymaster', got %s", cfg.Cache.Redis.MasterName)
	}
	if cfg.Cache.Redis.EncryptedBasicAuth != "rediscipher.redistag" {
		t.Errorf("expected Redis EncryptedBasicAuth, got %s", cfg.Cache.Redis.EncryptedBasicAuth)
	}
	if cfg.BasicAuth.Username != "admin" || cfg.BasicAuth.EncryptedAuth != "authcipher.authtag" {
		t.Errorf("expected BasicAuth username/encryptedAuth, got %+v", cfg.BasicAuth)
	}
	if cfg.Crypto.PWDSecretKey != "my32bytesecretkey01234567890123" || cfg.Crypto.PWDiv != "my12byteiv12" {
		t.Errorf("expected Crypto vault keys, got %+v", cfg.Crypto)
	}
}
