package config

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"go-bootstrap/internal/system/version"
)

func TestConfigValidation(t *testing.T) {
	cfg := Config{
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
		Postgres: PostgresConfig{
			Host:     "localhost",
			Port:     5432,
			User:     "postgres",
			Database: "superapp",
		},
		Cache: CacheConfig{
			Redis: RedisConfig{
				Address:      "localhost:6379",
				DialTimeout:  5 * time.Second,
				ReadTimeout:  3 * time.Second,
				WriteTimeout: 3 * time.Second,
			},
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

	// Test Postgres DSN
	if dsn := cfg.Postgres.DSN(); dsn != "host=localhost port=5432 user=postgres password= dbname=superapp sslmode=disable" {
		t.Fatalf("unexpected DSN output: %s", dsn)
	}

	cfg.Postgres.Host = ""
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error on empty postgres host, got nil")
	}
	cfg.Postgres.Host = "localhost"

	cfg.Cache.Redis.Address = ""
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error on empty redis address, got nil")
	}
}

func TestLoadDirectEnv(t *testing.T) {
	os.Setenv("ENVIRONMENT", "production")
	os.Setenv("AUTH_JWT_SECRET", "super-secret-key-1234567890123456")
	os.Setenv("MONGO_URI", "mongodb://test-cluster:27017")
	os.Setenv("MONGO_DATABASE", "test_db")
	os.Setenv("POSTGRES_DATABASE_HOST", "postgres-cluster")
	os.Setenv("POSTGRES_DATABASE_USER", "postgres")
	os.Setenv("POSTGRES_DATABASE_NAME", "postgres_db")
	os.Setenv("REDIS_HOST", "redis-cluster")
	defer os.Unsetenv("ENVIRONMENT")
	defer os.Unsetenv("AUTH_JWT_SECRET")
	defer os.Unsetenv("MONGO_URI")
	defer os.Unsetenv("MONGO_DATABASE")
	defer os.Unsetenv("POSTGRES_DATABASE_HOST")
	defer os.Unsetenv("POSTGRES_DATABASE_USER")
	defer os.Unsetenv("POSTGRES_DATABASE_NAME")
	defer os.Unsetenv("REDIS_HOST")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.Environment != EnvironmentProduction {
		t.Fatalf("expected Environment production, got %q", cfg.Environment)
	}
	if cfg.Mongo.URI != "mongodb://test-cluster:27017" {
		t.Fatalf("expected Mongo URI 'mongodb://test-cluster:27017', got %q", cfg.Mongo.URI)
	}
	if cfg.Postgres.Host != "postgres-cluster" {
		t.Fatalf("expected Postgres Host 'postgres-cluster', got %q", cfg.Postgres.Host)
	}
	if cfg.Cache.Redis.Host != "redis-cluster" {
		t.Fatalf("expected Redis Host 'redis-cluster', got %q", cfg.Cache.Redis.Host)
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
		"REDIS_HOST":                  "sentinel1,sentinel2",
		"REDIS_PORT":                  "26379",
		"REDIS_BASICAUTH":             "rediscipher.redistag",
		"REDIS_SENTINEL_ENABLED":      "true",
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
	if cfg.BasicAuth.EncryptedAuth != "authcipher.authtag" {
		t.Errorf("expected BasicAuth encryptedAuth, got %+v", cfg.BasicAuth)
	}
	if cfg.Crypto.PWDSecretKey != "my32bytesecretkey01234567890123" || cfg.Crypto.PWDiv != "my12byteiv12" {
		t.Errorf("expected Crypto vault keys, got %+v", cfg.Crypto)
	}
}

func TestLoadVaultProductionFormat(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get("X-Vault-Token")
		if token != "mock-vault-token" {
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"errors":["permission denied"]}`))
			return
		}

		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/secret/data/cas":
			json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"data": map[string]any{
						"SERVICE_NAME":                "cas-prod-service",
						"CAS_PORT":                    8090,
						"MONGODB_URL":                 "mongodb://mongo.bank.internal:27017",
						"MONGODB_DBNAME":              "cas_prod_mongo_db",
						"CAS_DB":                      "cas_prod_db",
						"POSTGRES_DATABASE_HOST":      "postgres.bank.internal",
						"POSTGRES_DATABASE_PORT":      5432,
						"POSTGRES_DATABASE_BASICAUTH": "pgcipher.pgtag",
						"REDIS_HOST":                  "sentinel-1.bank.internal,sentinel-2.bank.internal",
						"REDIS_PORT":                  26379,
						"BASIC_BASICAUTH":             "auth-cipher.auth-tag",
						"_JWTSECRET":                  "prod-jwt-secret-key-0123456789",
						"PWDSecretKey":                "pwd-secret-32-byte-key-12345678",
						"PWDiv":                       "pwd-iv-12-byte",
					},
				},
			})
		case "/v1/secret/data/enc":
			json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"data": map[string]any{
						"SERVER_PRIVATE_KEY": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
						"SERVER_PUBLIC_KEY":  "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210",
					},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"errors":["not found"]}`))
		}
	}))
	defer server.Close()

	t.Setenv("VAULT_ADDR", server.URL)
	t.Setenv("VAULT_TOKEN", "mock-vault-token")
	t.Setenv("VAULT_PATH_CARD", "secret/data/cas")
	t.Setenv("VAULT_ENCRYPTION_PATH", "secret/data/enc")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load from mock production Vault failed: %v", err)
	}

	if cfg.Vault.Address != server.URL {
		t.Errorf("expected Vault address %s, got %s", server.URL, cfg.Vault.Address)
	}
	if cfg.Vault.Path != "secret/data/cas" {
		t.Errorf("expected Vault path 'secret/data/cas', got %s", cfg.Vault.Path)
	}
	if cfg.Vault.EncryptionPath != "secret/data/enc" {
		t.Errorf("expected Vault enc path 'secret/data/enc', got %s", cfg.Vault.EncryptionPath)
	}
	if cfg.HTTP.Port != 8090 {
		t.Errorf("expected HTTP Port 8090, got %d", cfg.HTTP.Port)
	}
	if cfg.Mongo.URI != "mongodb://mongo.bank.internal:27017" {
		t.Errorf("expected Mongo URI, got %s", cfg.Mongo.URI)
	}
	if cfg.Postgres.Host != "postgres.bank.internal" {
		t.Errorf("expected Postgres host 'postgres.bank.internal', got %s", cfg.Postgres.Host)
	}
	if cfg.Postgres.Database != "cas_prod_db" {
		t.Errorf("expected Postgres db 'cas_prod_db', got %s", cfg.Postgres.Database)
	}
	if !cfg.Cache.Redis.SentinelEnabled {
		t.Errorf("expected Redis SentinelEnabled to be auto-detected from comma-separated host")
	}
	if cfg.Crypto.PWDSecretKey != "pwd-secret-32-byte-key-12345678" {
		t.Errorf("expected PWDSecretKey, got %s", cfg.Crypto.PWDSecretKey)
	}
	if cfg.Auth.JWTSecret != "prod-jwt-secret-key-0123456789" {
		t.Errorf("expected JWTSecret, got %s", cfg.Auth.JWTSecret)
	}
}

func TestLoadVaultNestedFormat(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"data": map[string]any{
					"serviceName":     "nested-json-service",
					"environment":     "production",
					"shutdownTimeout": "15s",
					"log": map[string]any{
						"level":  "info",
						"format": "json",
					},
					"http": map[string]any{
						"port": 9000,
						"host": "0.0.0.0",
					},
					"mongo": map[string]any{
						"uri":      "mongodb://nested-mongo:27017",
						"database": "nested_db",
					},
					"auth": map[string]any{
						"jwtSecret": "nested-secret-01234567890123456789",
					},
					"postgres": map[string]any{
						"host":     "nested-postgres",
						"port":     5432,
						"user":     "nested_user",
						"database": "nested_db",
					},
					"cache": map[string]any{
						"redis": map[string]any{
							"address": "nested-redis:6379",
						},
					},
				},
			},
		})
	}))
	defer server.Close()

	t.Setenv("VAULT_ADDR", server.URL)
	t.Setenv("VAULT_TOKEN", "mock-nested-token")
	t.Setenv("VAULT_PATH", "secret/data/modern")
	t.Setenv("VAULT_ENCRYPTION_PATH", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load from nested Vault failed: %v", err)
	}

	if cfg.HTTP.Port != 9000 {
		t.Errorf("expected HTTP Port 9000, got %d", cfg.HTTP.Port)
	}
	if cfg.Mongo.Database != "nested_db" {
		t.Errorf("expected Mongo db 'nested_db', got %s", cfg.Mongo.Database)
	}
}

func TestSuperapCardsMSCompatibility(t *testing.T) {
	// Mock Vault server returning exact superap-cards-ms production schema
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/secret/data/cards" {
			json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"data": map[string]any{
						"CARD_PORT":                 "8085",
						"PG_URI":                    "postgresql://user:pass@10.0.0.1:5432/[PG_DB]?sslmode=disable",
						"DATABASE_NAME":             "superapp_cards_db",
						"MONGODB_URL":               "mongodb://mongo-cards:27017",
						"MONGODB_DBNAME":            "superapp_cards_mongo_db",
						"MONGO_HOST":                "mongo-cards",
						"MONGO_BASICAUTH":           "mongo-auth-hash.tag",
						"POSTGRES_BASICAUTH":        "pg-auth-hash.tag",
						"SHEBAMILES_BASICAUTH":      "shebamiles-creds.tag",
						"MASTERCARD_BASE_URL":       "https://api.mastercard.com",
						"MASTERCARD_CO_BRANDED_URL": "https://cobranded.mastercard.com",
						"MASTERCARD_API_KEY":        "mc-api-key-xyz123",
						"MAXIMUM_REQUEST_CAP":       50000.5,
						"ISSUANCE_FEE":              100.0,
						"DASHEN_SMS_URL":            "https://sms.dashen.bank/send",
						"APPROVE_SECRET":            "my-approval-secret-key",
						"REDIS_HOST":                "redis-1:26379,redis-2:26379",
						"_JWTSECRET":                "cards-jwt-secret-1234567890123456",
						"PWDSecretKey":              "32-byte-secret-cards-1234567890",
						"PWDiv":                     "12-byte-iv-12",
					},
				},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	t.Setenv("VAULT_ADDR", server.URL)
	t.Setenv("VAULT_TOKEN", "cards-token")
	t.Setenv("VAULT_PATH_CARD", "secret/data/cards")
	t.Setenv("VAULT_ENCRYPTION_PATH", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load cards-ms Vault config failed: %v", err)
	}

	// 1. HTTP Port from CARD_PORT
	if cfg.HTTP.Port != 8085 {
		t.Errorf("expected HTTP Port 8085 from CARD_PORT, got %d", cfg.HTTP.Port)
	}

	// 2. Postgres URI and template replacement
	if cfg.Postgres.URI != "postgresql://user:pass@10.0.0.1:5432/[PG_DB]?sslmode=disable" {
		t.Errorf("expected Postgres URI, got %s", cfg.Postgres.URI)
	}
	if dsn := cfg.Postgres.DSN(); dsn != "postgresql://user:pass@10.0.0.1:5432/superapp_cards_db?sslmode=disable" {
		t.Errorf("expected [PG_DB] replaced with superapp_cards_db, got %s", dsn)
	}

	// 3. Normalized alias fallbacks
	if cfg.Postgres.Database != "superapp_cards_db" {
		t.Errorf("expected Postgres Database superapp_cards_db, got %s", cfg.Postgres.Database)
	}
	if cfg.Postgres.EncryptedBasicAuth != "pg-auth-hash.tag" {
		t.Errorf("expected normalized POSTGRES_DATABASE_BASICAUTH, got %s", cfg.Postgres.EncryptedBasicAuth)
	}
	if cfg.Mongo.EncryptedBasicAuth != "mongo-auth-hash.tag" {
		t.Errorf("expected normalized MONGODB_BASICAUTH, got %s", cfg.Mongo.EncryptedBasicAuth)
	}
}

func TestSharedProductionSecretWithoutServiceName(t *testing.T) {
	// A single shared Vault secret containing database, redis, and auth secrets used by multiple microservices
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/secret/data/shared-banking-cluster" {
			json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"data": map[string]any{
						// Note: NO SERVICE_NAME or serviceName present!
						"HTTP_PORT":              "8080",
						"ENVIRONMENT":            "production",
						"MONGODB_URL":            "mongodb://shared-mongo.internal:27017",
						"MONGODB_DBNAME":         "shared_db",
						"POSTGRES_DATABASE_HOST": "shared-postgres.internal",
						"POSTGRES_DATABASE_PORT": "5432",
						"POSTGRES_DATABASE_USER": "shared_pg_user",
						"CAS_DB":                 "shared_service_db",
						"REDIS_HOST":             "shared-redis:6379",
						"_JWTSECRET":             "shared-cluster-jwt-secret-1234567890",
						"PWDSecretKey":           "32-byte-secret-key-123456789012",
						"PWDiv":                  "12-byte-iv-12",
					},
				},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	t.Setenv("VAULT_ADDR", server.URL)
	t.Setenv("VAULT_TOKEN", "shared-token")
	t.Setenv("VAULT_PATH", "secret/data/shared-banking-cluster")
	t.Setenv("VAULT_ENCRYPTION_PATH", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load shared Vault secret failed: %v", err)
	}

	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate failed for shared secret without ServiceName: %v", err)
	}

	// Service name is a compile-time binary property, not a Vault config property
	if version.Current().ServiceName != "go-bootstrap" {
		t.Errorf("expected version.Current().ServiceName 'go-bootstrap', got %s", version.Current().ServiceName)
	}
}

func TestZeroToleranceForHardcodedFallbacks(t *testing.T) {
	// Mock Vault secret missing Mongo URI
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"data": map[string]any{
					"HTTP_PORT":   "8080",
					"ENVIRONMENT": "production",
					"_JWTSECRET":  "valid-jwt-secret-1234567890123456",
					// Note: MONGODB_URL and MONGODB_DBNAME are missing!
				},
			},
		})
	}))
	defer server.Close()

	t.Setenv("VAULT_ADDR", server.URL)
	t.Setenv("VAULT_TOKEN", "test-token")
	t.Setenv("VAULT_PATH_CARD", "secret/data/cards")
	t.Setenv("VAULT_ENCRYPTION_PATH", "")

	_, err := Load()
	if err == nil {
		t.Fatal("expected failure when Mongo URI is missing, got nil (hardcoded fallback was unexpectedly used)")
	}
}

func TestMapstructureDecode(t *testing.T) {
	vaultData := map[string]any{
		"MONGODB_URL":                 "mongodb://mongo.bank.internal:27017",
		"MONGODB_DBNAME":              "prod_mongo_db",
		"MONGODB_BASICAUTH":           "mongo_cipher.tag",
		"POSTGRES_DATABASE_HOST":      "pg.bank.internal",
		"POSTGRES_DATABASE_PORT":      5432,
		"POSTGRES_DATABASE_NAME":      "prod_pg_db",
		"POSTGRES_DATABASE_BASICAUTH": "pg_cipher.tag",
		"REDIS_HOST":                  "redis.bank.internal",
		"REDIS_PORT":                  6379,
		"REDIS_BASICAUTH":             "redis_cipher.tag",
		"BASIC_BASICAUTH":             "basic_cipher.tag",
		"_JWTSECRET":                  "secret-jwt-123456",
		"PWDSecretKey":                "pwd-secret-key-32bytes1234567890",
		"PWDiv":                       "pwd-iv-12bytes",
		"HTTP_PORT":                   8080,
		"NODE_ENV":                    "production",
	}

	var cfg Config
	if err := Decode(vaultData, &cfg); err != nil {
		t.Fatalf("Decode failed: %v", err)
	}

	if cfg.Mongo.Database != "prod_mongo_db" {
		t.Errorf("expected Mongo.Database 'prod_mongo_db', got %s", cfg.Mongo.Database)
	}
	if cfg.Mongo.URI != "mongodb://mongo.bank.internal:27017" {
		t.Errorf("expected Mongo.URI 'mongodb://mongo.bank.internal:27017', got %s", cfg.Mongo.URI)
	}
	if cfg.Mongo.EncryptedBasicAuth != "mongo_cipher.tag" {
		t.Errorf("expected Mongo.EncryptedBasicAuth 'mongo_cipher.tag', got %s", cfg.Mongo.EncryptedBasicAuth)
	}
	if cfg.Postgres.Database != "prod_pg_db" {
		t.Errorf("expected Postgres.Database 'prod_pg_db', got %s", cfg.Postgres.Database)
	}
	if cfg.Postgres.Host != "pg.bank.internal" || cfg.Postgres.Port != 5432 {
		t.Errorf("expected Postgres host:port pg.bank.internal:5432, got %s:%d", cfg.Postgres.Host, cfg.Postgres.Port)
	}
	if cfg.Postgres.EncryptedBasicAuth != "pg_cipher.tag" {
		t.Errorf("expected Postgres.EncryptedBasicAuth 'pg_cipher.tag', got %s", cfg.Postgres.EncryptedBasicAuth)
	}
	if cfg.Cache.Redis.Host != "redis.bank.internal" || cfg.Cache.Redis.Port != 6379 {
		t.Errorf("expected Redis host:port redis.bank.internal:6379, got %s:%d", cfg.Cache.Redis.Host, cfg.Cache.Redis.Port)
	}
	if cfg.Cache.Redis.EncryptedBasicAuth != "redis_cipher.tag" {
		t.Errorf("expected Redis.EncryptedBasicAuth 'redis_cipher.tag', got %s", cfg.Cache.Redis.EncryptedBasicAuth)
	}
	if cfg.BasicAuth.EncryptedAuth != "basic_cipher.tag" {
		t.Errorf("expected BasicAuth.EncryptedAuth 'basic_cipher.tag', got %s", cfg.BasicAuth.EncryptedAuth)
	}
	if cfg.Auth.JWTSecret != "secret-jwt-123456" {
		t.Errorf("expected Auth.JWTSecret 'secret-jwt-123456', got %s", cfg.Auth.JWTSecret)
	}
	if cfg.Crypto.PWDSecretKey != "pwd-secret-key-32bytes1234567890" {
		t.Errorf("expected Crypto.PWDSecretKey, got %s", cfg.Crypto.PWDSecretKey)
	}
	if cfg.Crypto.PWDiv != "pwd-iv-12bytes" {
		t.Errorf("expected Crypto.PWDiv, got %s", cfg.Crypto.PWDiv)
	}
	if cfg.HTTP.Port != 8080 {
		t.Errorf("expected HTTP.Port 8080, got %d", cfg.HTTP.Port)
	}
}
