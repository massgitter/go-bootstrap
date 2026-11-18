package config

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"go-bootstrap/internal/system/version"

	"github.com/go-viper/mapstructure/v2"
)

func TestConfigValidation(t *testing.T) {
	cfg := Config{
		Environment:     EnvironmentDevelopment,
		ShutdownTimeout: 5 * time.Second,
		HTTP: HTTPConfig{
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
	os.Setenv("NODE_ENV", "production")
	os.Setenv("_JWTSECRET", "super-secret-key-1234567890123456")
	os.Setenv("MONGODB_URL", "mongodb://test-cluster:27017")
	os.Setenv("MONGODB_DBNAME", "test_db")
	os.Setenv("POSTGRES_DATABASE_HOST", "postgres-cluster")
	os.Setenv("POSTGRES_DATABASE_USER", "postgres")
	os.Setenv("POSTGRES_DATABASE_NAME", "postgres_db")
	os.Setenv("REDIS_HOST", "redis-cluster")
	defer os.Unsetenv("NODE_ENV")
	defer os.Unsetenv("_JWTSECRET")
	defer os.Unsetenv("MONGODB_URL")
	defer os.Unsetenv("MONGODB_DBNAME")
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
		"MONGODB_URL":                 "mongodb://mongo-cluster:27017",
		"MONGODB_DBNAME":              "cas_db",
		"MONGODB_BASICAUTH":           "deadbeef.0123456789abcdef",
		"POSTGRES_DATABASE_NAME":      "cas_postgres_db",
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
						"MONGODB_URL":                 "mongodb://mongo.bank.internal:27017",
						"MONGODB_DBNAME":              "cas_prod_mongo_db",
						"POSTGRES_DATABASE_NAME":      "cas_prod_db",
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
					"environment":     "production",
					"shutdownTimeout": "15s",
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
	t.Setenv("VAULT_PATH_CARD", "secret/data/modern")
	t.Setenv("VAULT_ENCRYPTION_PATH", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load from nested Vault failed: %v", err)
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
						"PG_URI":                      "postgresql://user:pass@10.0.0.1:5432/[PG_DB]?sslmode=disable",
						"POSTGRES_DATABASE_NAME":      "superapp_cards_db",
						"MONGODB_URL":                 "mongodb://mongo-cards:27017",
						"MONGODB_DBNAME":              "superapp_cards_mongo_db",
						"MONGODB_HOST":                "mongo-cards",
						"MONGODB_BASICAUTH":           "mongo-auth-hash.tag",
						"POSTGRES_DATABASE_BASICAUTH": "pg-auth-hash.tag",
						"SHEBAMILES_BASICAUTH":        "shebamiles-creds.tag",
						"MASTERCARD_BASE_URL":         "https://api.mastercard.com",
						"MASTERCARD_CO_BRANDED_URL":   "https://cobranded.mastercard.com",
						"MASTERCARD_API_KEY":          "mc-api-key-xyz123",
						"MAXIMUM_REQUEST_CAP":         50000.5,
						"ISSUANCE_FEE":                100.0,
						"DASHEN_SMS_URL":              "https://sms.dashen.bank/send",
						"APPROVE_SECRET":              "my-approval-secret-key",
						"REDIS_HOST":                  "redis-1:26379,redis-2:26379",
						"_JWTSECRET":                  "cards-jwt-secret-1234567890123456",
						"PWDSecretKey":                "32-byte-secret-cards-1234567890",
						"PWDiv":                       "12-byte-iv-12",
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

	// 1. Postgres URI and template replacement
	if cfg.Postgres.URI != "postgresql://user:pass@10.0.0.1:5432/[PG_DB]?sslmode=disable" {
		t.Errorf("expected Postgres URI, got %s", cfg.Postgres.URI)
	}
	if dsn := cfg.Postgres.DSN(); dsn != "postgresql://user:pass@10.0.0.1:5432/superapp_cards_db?sslmode=disable" {
		t.Errorf("expected [PG_DB] replaced with superapp_cards_db, got %s", dsn)
	}

	// 3. Database & Auth fields
	if cfg.Postgres.Database != "superapp_cards_db" {
		t.Errorf("expected Postgres Database superapp_cards_db, got %s", cfg.Postgres.Database)
	}
	if cfg.Postgres.EncryptedBasicAuth != "pg-auth-hash.tag" {
		t.Errorf("expected POSTGRES_DATABASE_BASICAUTH, got %s", cfg.Postgres.EncryptedBasicAuth)
	}
	if cfg.Mongo.EncryptedBasicAuth != "mongo-auth-hash.tag" {
		t.Errorf("expected MONGODB_BASICAUTH, got %s", cfg.Mongo.EncryptedBasicAuth)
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
						"NODE_ENV":               "production",
						"MONGODB_URL":            "mongodb://shared-mongo.internal:27017",
						"MONGODB_DBNAME":         "shared_db",
						"POSTGRES_DATABASE_HOST": "shared-postgres.internal",
						"POSTGRES_DATABASE_PORT": "5432",
						"POSTGRES_DATABASE_USER": "shared_pg_user",
						"POSTGRES_DATABASE_NAME": "shared_service_db",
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
	t.Setenv("VAULT_PATH_CARD", "secret/data/shared-banking-cluster")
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
					"NODE_ENV":   "production",
					"_JWTSECRET": "valid-jwt-secret-1234567890123456",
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
}

func TestLoadGroupedHuluCoreApiVaultFormat(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/secret/data/hulu" {
			json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"data": map[string]any{
						"environment":     "development",
						"logLevel":        "INFO",
						"shutdownTimeout": "15s",
						"serviceName":     "hulu-core-api",
						"http": map[string]any{
							"readTimeout":         "10s",
							"writeTimeout":        "10s",
							"idleTimeout":         "60s",
							"readHeaderTimeout":   "5s",
							"allowedOrigins":      []string{"http://localhost:3000"},
							"maxRequestBodyBytes": 2097152,
							"rateLimitPerMinute":  600,
						},
						"mongo": map[string]any{
							"connectTimeout": "10s",
							"database":       "hulu_core",
							"uri":            "mongodb://localhost:27017",
							"basicAuth":      "mongo-cipher.tag",
						},
						"postgres": map[string]any{
							"host":      "localhost",
							"port":      5432,
							"user":      "postgres",
							"database":  "superapp",
							"basicAuth": "pgcipher.tag",
						},
						"auth": map[string]any{
							"accessTokenTtl":     "1h",
							"refreshTokenTtl":    "168h",
							"jwtSecret":          "sGsr+IlftaiBB1bvDNMgrnuKSgfYPKhResCurRAxqAE=",
							"internalSyncSecret": "fUKVq46vY2w8W2xkqk0lAJmpWBqJY39s2baBywlKAlg=",
						},
						"basicAuth": map[string]any{
							"basicAuth": "auth-cipher.tag",
						},
						"cache": map[string]any{
							"memory": map[string]any{
								"defaultTTL": "2m",
								"enabled":    true,
								"maxEntries": 5000,
							},
							"redis": map[string]any{
								"address":      "localhost:6379",
								"db":           0,
								"dialTimeout":  "5s",
								"readTimeout":  "3s",
								"writeTimeout": "3s",
								"basicAuth":    "redis-cipher.tag",
							},
						},
						"crypto": map[string]any{
							"pwdSecretKey": "my32bytesecretkey01234567890123",
							"pwdIv":        "my12byteiv12",
						},
					},
				},
			})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	t.Setenv("VAULT_ADDR", server.URL)
	t.Setenv("VAULT_TOKEN", "mock-hulu-token")
	t.Setenv("VAULT_PATH_CARD", "secret/data/hulu")
	t.Setenv("VAULT_ENCRYPTION_PATH", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load grouped Vault config failed: %v", err)
	}

	if cfg.Environment != EnvironmentDevelopment {
		t.Errorf("expected EnvironmentDevelopment, got %v", cfg.Environment)
	}
	if cfg.LogLevel != slog.LevelInfo {
		t.Errorf("expected LogLevel INFO, got %v", cfg.LogLevel)
	}
	if cfg.ShutdownTimeout != 15*time.Second {
		t.Errorf("expected ShutdownTimeout 15s, got %v", cfg.ShutdownTimeout)
	}
	if cfg.HTTP.ReadTimeout != 10*time.Second {
		t.Errorf("expected HTTP.ReadTimeout 10s, got %v", cfg.HTTP.ReadTimeout)
	}
	if cfg.HTTP.RateLimitPerMinute != 600 {
		t.Errorf("expected RateLimitPerMinute 600, got %d", cfg.HTTP.RateLimitPerMinute)
	}
	if cfg.Mongo.Database != "hulu_core" {
		t.Errorf("expected Mongo.Database 'hulu_core', got %s", cfg.Mongo.Database)
	}
	if cfg.Mongo.URI != "mongodb://localhost:27017" {
		t.Errorf("expected Mongo.URI 'mongodb://localhost:27017', got %s", cfg.Mongo.URI)
	}
	if cfg.Mongo.EncryptedBasicAuth != "mongo-cipher.tag" {
		t.Errorf("expected Mongo.EncryptedBasicAuth 'mongo-cipher.tag', got %s", cfg.Mongo.EncryptedBasicAuth)
	}
	if cfg.Postgres.Host != "localhost" || cfg.Postgres.Port != 5432 {
		t.Errorf("expected Postgres host:port localhost:5432, got %s:%d", cfg.Postgres.Host, cfg.Postgres.Port)
	}
	if cfg.Auth.JWTSecret != "sGsr+IlftaiBB1bvDNMgrnuKSgfYPKhResCurRAxqAE=" {
		t.Errorf("expected Auth.JWTSecret, got %s", cfg.Auth.JWTSecret)
	}
	if cfg.Auth.AccessTokenTTL != time.Hour {
		t.Errorf("expected AccessTokenTTL 1h, got %v", cfg.Auth.AccessTokenTTL)
	}
	if cfg.Cache.Redis.Address != "localhost:6379" {
		t.Errorf("expected Redis.Address 'localhost:6379', got %s", cfg.Cache.Redis.Address)
	}
	if !cfg.Cache.Memory.Enabled || cfg.Cache.Memory.MaxEntries != 5000 {
		t.Errorf("expected Memory cache enabled with 5000 entries, got enabled=%v entries=%d",
			cfg.Cache.Memory.Enabled, cfg.Cache.Memory.MaxEntries)
	}
	if cfg.Crypto.PWDSecretKey != "my32bytesecretkey01234567890123" {
		t.Errorf("expected Crypto.PWDSecretKey, got %s", cfg.Crypto.PWDSecretKey)
	}
	if cfg.Crypto.PWDiv != "my12byteiv12" {
		t.Errorf("expected Crypto.PWDiv, got %s", cfg.Crypto.PWDiv)
	}
}

func TestHTTPConfigAddress(t *testing.T) {
	httpCfg := HTTPConfig{}

	// 1. Explicit port provided
	if addr := httpCfg.Address(8085); addr != ":8085" {
		t.Errorf("expected :8085, got %s", addr)
	}

	// 2. Default when no port provided and no PORT env
	os.Unsetenv("PORT")
	if addr := httpCfg.Address(); addr != ":8080" {
		t.Errorf("expected :8080, got %s", addr)
	}

	// 3. Fallback to PORT env var
	os.Setenv("PORT", "9090")
	defer os.Unsetenv("PORT")
	if addr := httpCfg.Address(); addr != ":9090" {
		t.Errorf("expected :9090, got %s", addr)
	}

	// 4. Fallback to PORT env var already prefixed with colon
	os.Setenv("PORT", ":9091")
	if addr := httpCfg.Address(); addr != ":9091" {
		t.Errorf("expected :9091, got %s", addr)
	}

	// 5. Explicit port takes precedence over PORT env var
	if addr := httpCfg.Address(8082); addr != ":8082" {
		t.Errorf("expected :8082, got %s", addr)
	}
}

func TestSensitiveValueRedaction(t *testing.T) {
	// 1. Test MaskSecret helper
	if MaskSecret("") != "" {
		t.Errorf("expected empty string for empty secret, got %s", MaskSecret(""))
	}
	if MaskSecret("super-secret-password") != RedactedPlaceholder {
		t.Errorf("expected %s for secret, got %s", RedactedPlaceholder, MaskSecret("super-secret-password"))
	}

	// 2. Test MaskURI helper
	mongoURI := "mongodb://admin:secretPass123@mongo.internal:27017/admin?ssl=true"
	maskedMongo := MaskURI(mongoURI)
	if strings.Contains(maskedMongo, "secretPass123") {
		t.Errorf("expected password to be masked, got %s", maskedMongo)
	}
	if !strings.Contains(maskedMongo, "mongodb://admin:******@mongo.internal:27017") {
		t.Errorf("unexpected masked mongo URI: %s", maskedMongo)
	}

	pgURI := "postgresql://dbuser:pgPass987@postgres.internal:5432/superapp"
	maskedPG := MaskURI(pgURI)
	if strings.Contains(maskedPG, "pgPass987") {
		t.Errorf("expected password to be masked, got %s", maskedPG)
	}
	if !strings.Contains(maskedPG, "postgresql://dbuser:******@postgres.internal:5432") {
		t.Errorf("unexpected masked postgres URI: %s", maskedPG)
	}

	pgDSN := "host=localhost port=5432 user=postgres password=secretpass dbname=test"
	maskedDSN := MaskURI(pgDSN)
	if strings.Contains(maskedDSN, "secretpass") {
		t.Errorf("expected password to be masked in DSN, got %s", maskedDSN)
	}
	if !strings.Contains(maskedDSN, "password=******") {
		t.Errorf("unexpected masked DSN: %s", maskedDSN)
	}

	// 3. Test Config.Redacted()
	rawCfg := Config{
		Environment:     EnvironmentProduction,
		LogLevel:        slog.LevelInfo,
		ShutdownTimeout: 10 * time.Second,
		HTTP: HTTPConfig{
			ReadTimeout: 5 * time.Second,
		},
		Mongo: MongoConfig{
			URI:                mongoURI,
			Database:           "app_db",
			EncryptedBasicAuth: "encrypted-mongo-basicauth-token",
		},
		Postgres: PostgresConfig{
			URI:                pgURI,
			Host:               "localhost",
			Port:               5432,
			User:               "postgres",
			Password:           "topsecret-pg-pass",
			Database:           "app_db",
			EncryptedBasicAuth: "encrypted-pg-basicauth-token",
		},
		Auth: AuthConfig{
			JWTSecret:          "raw-jwt-secret-key-32-chars-long!",
			AccessTokenTTL:     time.Hour,
			RefreshTokenTTL:    24 * time.Hour,
			InternalSyncSecret: "raw-internal-sync-secret-value",
		},
		BasicAuth: BasicAuthConfig{
			EncryptedAuth: "encrypted-basicauth-payload",
		},
		Cache: CacheConfig{
			Redis: RedisConfig{
				Address:            "localhost:6379",
				Password:           "redis-secret-pass",
				EncryptedBasicAuth: "encrypted-redis-basicauth",
			},
		},
		Crypto: CryptoConfig{
			PWDSecretKey: "raw-pwd-secret-key-32-chars-long!",
			PWDiv:        "raw-pwd-iv-12",
		},
	}

	redacted := rawCfg.Redacted()

	// Verify original config was NOT mutated
	if rawCfg.Auth.JWTSecret != "raw-jwt-secret-key-32-chars-long!" {
		t.Errorf("original config was mutated! JWTSecret=%s", rawCfg.Auth.JWTSecret)
	}
	if rawCfg.Postgres.Password != "topsecret-pg-pass" {
		t.Errorf("original config was mutated! Postgres.Password=%s", rawCfg.Postgres.Password)
	}

	// Verify redacted copy has masked values
	if redacted.Auth.JWTSecret != RedactedPlaceholder {
		t.Errorf("expected redacted JWTSecret, got %s", redacted.Auth.JWTSecret)
	}
	if redacted.Auth.InternalSyncSecret != RedactedPlaceholder {
		t.Errorf("expected redacted InternalSyncSecret, got %s", redacted.Auth.InternalSyncSecret)
	}
	if redacted.Crypto.PWDSecretKey != RedactedPlaceholder {
		t.Errorf("expected redacted PWDSecretKey, got %s", redacted.Crypto.PWDSecretKey)
	}
	if redacted.Crypto.PWDiv != RedactedPlaceholder {
		t.Errorf("expected redacted PWDiv, got %s", redacted.Crypto.PWDiv)
	}
	if redacted.BasicAuth.EncryptedAuth != RedactedPlaceholder {
		t.Errorf("expected redacted BasicAuth, got %s", redacted.BasicAuth.EncryptedAuth)
	}
	if redacted.Postgres.Password != RedactedPlaceholder {
		t.Errorf("expected redacted Postgres password, got %s", redacted.Postgres.Password)
	}
	if redacted.Postgres.EncryptedBasicAuth != RedactedPlaceholder {
		t.Errorf("expected redacted Postgres basicAuth, got %s", redacted.Postgres.EncryptedBasicAuth)
	}
	if strings.Contains(redacted.Postgres.URI, "pgPass987") {
		t.Errorf("expected redacted Postgres URI, got %s", redacted.Postgres.URI)
	}
	if redacted.Cache.Redis.Password != RedactedPlaceholder {
		t.Errorf("expected redacted Redis password, got %s", redacted.Cache.Redis.Password)
	}
	if redacted.Cache.Redis.EncryptedBasicAuth != RedactedPlaceholder {
		t.Errorf("expected redacted Redis basicAuth, got %s", redacted.Cache.Redis.EncryptedBasicAuth)
	}
	if strings.Contains(redacted.Mongo.URI, "secretPass123") {
		t.Errorf("expected redacted Mongo URI, got %s", redacted.Mongo.URI)
	}

	// 4. Test String() and GoString()
	str := rawCfg.String()
	goStr := rawCfg.GoString()
	for _, secret := range []string{
		"raw-jwt-secret-key-32-chars-long!",
		"raw-internal-sync-secret-value",
		"raw-pwd-secret-key-32-chars-long!",
		"raw-pwd-iv-12",
		"topsecret-pg-pass",
		"pgPass987",
		"secretPass123",
		"redis-secret-pass",
	} {
		if strings.Contains(str, secret) {
			t.Errorf("raw secret %q leaked in String(): %s", secret, str)
		}
		if strings.Contains(goStr, secret) {
			t.Errorf("raw secret %q leaked in GoString(): %s", secret, goStr)
		}
	}

	// 5. Test slog.LogValuer
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	logger.Info("application config", "cfg", rawCfg)
	logOutput := buf.String()

	for _, secret := range []string{
		"raw-jwt-secret-key-32-chars-long!",
		"raw-internal-sync-secret-value",
		"raw-pwd-secret-key-32-chars-long!",
		"raw-pwd-iv-12",
		"topsecret-pg-pass",
		"pgPass987",
		"secretPass123",
		"redis-secret-pass",
	} {
		if strings.Contains(logOutput, secret) {
			t.Errorf("raw secret %q leaked in slog output: %s", secret, logOutput)
		}
	}
	if !strings.Contains(logOutput, RedactedPlaceholder) {
		t.Errorf("expected %s in slog output, got: %s", RedactedPlaceholder, logOutput)
	}
}

func TestSMSConfigRouting(t *testing.T) {
	dotEnv := map[string]any{
		"DASHEN_SMS_URL":     "http://sms.bank.internal:8080",
		"DASHEN_SMS_TIMEOUT": "12s",
	}

	normalized := normalizeConfigInput(dotEnv)
	if normalized["DASHEN_SMS_URL"] != "http://sms.bank.internal:8080" {
		t.Errorf("expected root DASHEN_SMS_URL 'http://sms.bank.internal:8080', got %v", normalized["DASHEN_SMS_URL"])
	}

	smsMap, ok := normalized["sms"].(map[string]any)
	if !ok {
		t.Fatalf("expected sms section in normalized map, got: %#v", normalized)
	}

	if smsMap["url"] != "http://sms.bank.internal:8080" {
		t.Errorf("expected sms.url 'http://sms.bank.internal:8080', got %v", smsMap["url"])
	}
	if smsMap["timeout"] != "12s" {
		t.Errorf("expected sms.timeout '12s', got %v", smsMap["timeout"])
	}
}

func TestDashenSMSURLDirectDecodingAndRedaction(t *testing.T) {
	vaultData := map[string]any{
		"DASHEN_SMS_URL": "http://soapuser:secretpass@soaprequest-service.uat.svc.cluster.local/v2.0/chatbirrapi/soap",
	}

	normalized := normalizeConfigInput(vaultData)
	var cfg Config
	decoder, err := mapstructure.NewDecoder(&mapstructure.DecoderConfig{
		Metadata:         nil,
		Result:           &cfg,
		WeaklyTypedInput: true,
	})
	if err != nil {
		t.Fatalf("failed to create decoder: %v", err)
	}
	if err := decoder.Decode(normalized); err != nil {
		t.Fatalf("failed to decode: %v", err)
	}

	applyDefaults(&cfg)

	if !strings.Contains(cfg.DashenSMSURL, "soaprequest-service") {
		t.Fatalf("expected DashenSMSURL to contain soaprequest-service, got: %s", cfg.DashenSMSURL)
	}
	if cfg.SMS.URL != cfg.DashenSMSURL {
		t.Errorf("expected SMS.URL to match DashenSMSURL (%s), got: %s", cfg.DashenSMSURL, cfg.SMS.URL)
	}

	redacted := cfg.Redacted()
	if strings.Contains(redacted.DashenSMSURL, "secretpass") {
		t.Errorf("expected sensitive password in DashenSMSURL to be redacted, got: %s", redacted.DashenSMSURL)
	}
	if !strings.Contains(redacted.DashenSMSURL, "******") {
		t.Errorf("expected '******' in redacted DashenSMSURL, got: %s", redacted.DashenSMSURL)
	}
}

func TestHTTPConfigBasePathAndRoutePrefix(t *testing.T) {
	tests := []struct {
		name           string
		basePath       string
		servicePath    string
		expectedBase   string
		expectedPrefix string
	}{
		{
			name:           "shared gateway base path with kiosk service",
			basePath:       "http://localhost:8080/v2.0/chatbirrapi",
			servicePath:    "kiosk",
			expectedBase:   "/v2.0/chatbirrapi",
			expectedPrefix: "/v2.0/chatbirrapi/kiosk",
		},
		{
			name:           "shared base path with mastercard service",
			basePath:       "/v2.0/chatbirrapi",
			servicePath:    "/mastercard/",
			expectedBase:   "/v2.0/chatbirrapi",
			expectedPrefix: "/v2.0/chatbirrapi/mastercard",
		},
		{
			name:           "shared base path with alias-profile service",
			basePath:       "https://api.superapp.internal:4112/v2.0/chatbirrapi/",
			servicePath:    "alias-profile",
			expectedBase:   "/v2.0/chatbirrapi",
			expectedPrefix: "/v2.0/chatbirrapi/alias-profile",
		},
		{
			name:           "shared base path with card-less service",
			basePath:       "/v2.0/chatbirrapi",
			servicePath:    "card-less",
			expectedBase:   "/v2.0/chatbirrapi",
			expectedPrefix: "/v2.0/chatbirrapi/card-less",
		},
		{
			name:           "base path only without service path",
			basePath:       "/v2.0/chatbirrapi",
			servicePath:    "",
			expectedBase:   "/v2.0/chatbirrapi",
			expectedPrefix: "/v2.0/chatbirrapi",
		},
		{
			name:           "empty base and service",
			basePath:       "",
			servicePath:    "",
			expectedBase:   "",
			expectedPrefix: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := HTTPConfig{BasePath: tc.basePath, ServicePath: tc.servicePath}
			if gotBase := cfg.NormalizedBasePath(); gotBase != tc.expectedBase {
				t.Errorf("NormalizedBasePath() for %q = %q, want %q", tc.basePath, gotBase, tc.expectedBase)
			}
			if gotPrefix := cfg.RoutePrefix(); gotPrefix != tc.expectedPrefix {
				t.Errorf("RoutePrefix() = %q, want %q", gotPrefix, tc.expectedPrefix)
			}
		})
	}
}

func TestConfigBasePathStructRouting(t *testing.T) {
	t.Run("dot notation matching struct path", func(t *testing.T) {
		input := map[string]any{
			"http.basePath":    "http://localhost:8080/v2.0/chatbirrapi",
			"http.servicePath": "kiosk",
		}

		var cfg Config
		if err := Decode(input, &cfg); err != nil {
			t.Fatalf("failed to decode: %v", err)
		}
		applyDefaults(&cfg)

		if cfg.HTTP.BasePath != "http://localhost:8080/v2.0/chatbirrapi" {
			t.Fatalf("expected HTTP.BasePath to be set, got: %q", cfg.HTTP.BasePath)
		}
		if normalizedBase := cfg.HTTP.NormalizedBasePath(); normalizedBase != "/v2.0/chatbirrapi" {
			t.Fatalf("expected NormalizedBasePath /v2.0/chatbirrapi, got: %q", normalizedBase)
		}
		if prefix := cfg.HTTP.RoutePrefix(); prefix != "/v2.0/chatbirrapi/kiosk" {
			t.Fatalf("expected RoutePrefix /v2.0/chatbirrapi/kiosk, got: %q", prefix)
		}
	})

	t.Run("nested map matching struct hierarchy", func(t *testing.T) {
		input := map[string]any{
			"http": map[string]any{
				"basePath":    "http://localhost:8080/v2.0/chatbirrapi",
				"servicePath": "kiosk",
			},
		}

		var cfg Config
		if err := Decode(input, &cfg); err != nil {
			t.Fatalf("failed to decode: %v", err)
		}
		applyDefaults(&cfg)

		if cfg.HTTP.BasePath != "http://localhost:8080/v2.0/chatbirrapi" {
			t.Fatalf("expected HTTP.BasePath to be set, got: %q", cfg.HTTP.BasePath)
		}
		if normalizedBase := cfg.HTTP.NormalizedBasePath(); normalizedBase != "/v2.0/chatbirrapi" {
			t.Fatalf("expected NormalizedBasePath /v2.0/chatbirrapi, got: %q", normalizedBase)
		}
		if prefix := cfg.HTTP.RoutePrefix(); prefix != "/v2.0/chatbirrapi/kiosk" {
			t.Fatalf("expected RoutePrefix /v2.0/chatbirrapi/kiosk, got: %q", prefix)
		}
	})
}

func TestCamelCaseMapstructure(t *testing.T) {
	input := map[string]any{
		"dashenSmsUrl": "http://sms.bank.internal:8080",
		"cache": map[string]any{
			"memory": map[string]any{
				"defaultTtl": "10m",
				"maxEntries": 500,
			},
		},
	}

	var cfg Config
	if err := Decode(input, &cfg); err != nil {
		t.Fatalf("failed to decode: %v", err)
	}
	applyDefaults(&cfg)

	if cfg.DashenSMSURL != "http://sms.bank.internal:8080" {
		t.Errorf("expected DashenSMSURL 'http://sms.bank.internal:8080', got %q", cfg.DashenSMSURL)
	}
	if cfg.Cache.Memory.DefaultTTL != 10*time.Minute {
		t.Errorf("expected Cache.Memory.DefaultTTL 10m, got %v", cfg.Cache.Memory.DefaultTTL)
	}
}





