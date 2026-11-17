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
	os.Setenv("ENVIRONMENT", "production")
	os.Setenv("AUTH_JWT_SECRET", "super-secret-key-1234567890123456")
	os.Setenv("MONGO_URI", "mongodb://test-cluster:27017")
	os.Setenv("MONGO_DATABASE", "test_db")
	defer os.Unsetenv("ENVIRONMENT")
	defer os.Unsetenv("AUTH_JWT_SECRET")
	defer os.Unsetenv("MONGO_URI")
	defer os.Unsetenv("MONGO_DATABASE")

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
						"SERVICE_NAME":           "cas-prod-service",
						"CAS_PORT":               8090,
						"MONGODB_URL":                 "mongodb://mongo.bank.internal:27017",
						"MONGODB_DBNAME":              "cas_prod_mongo_db",
						"CAS_DB":                      "cas_prod_db",
						"POSTGRES_DATABASE_HOST":      "postgres.bank.internal",
						"POSTGRES_DATABASE_PORT":      5432,
						"POSTGRES_DATABASE_BASICAUTH": "pgcipher.pgtag",
						"REDIS_HOST":             "sentinel-1.bank.internal,sentinel-2.bank.internal",
						"REDIS_PORT":             26379,
						"BASIC_BASICAUTH":        "auth-cipher.auth-tag",
						"_JWTSECRET":             "prod-jwt-secret-key-0123456789",
						"PWDSecretKey":           "pwd-secret-32-byte-key-12345678",
						"PWDiv":                  "pwd-iv-12-byte",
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

	if !cfg.Vault.Enabled {
		t.Errorf("expected cfg.Vault.Enabled to be true")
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
	if !cfg.Postgres.Enabled {
		t.Errorf("expected Postgres to be auto-enabled by presence of host")
	}
	if cfg.Postgres.Host != "postgres.bank.internal" {
		t.Errorf("expected Postgres host 'postgres.bank.internal', got %s", cfg.Postgres.Host)
	}
	if cfg.Postgres.Database != "cas_prod_db" {
		t.Errorf("expected Postgres db 'cas_prod_db', got %s", cfg.Postgres.Database)
	}
	if !cfg.Cache.Redis.Enabled {
		t.Errorf("expected Redis to be auto-enabled")
	}
	if !cfg.Cache.Redis.SentinelEnabled {
		t.Errorf("expected Redis SentinelEnabled to be auto-detected from comma-separated host")
	}
	if cfg.Get("SERVER_PRIVATE_KEY") != "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" {
		t.Errorf("expected SERVER_PRIVATE_KEY from enc path via cfg.Get(), got %s", cfg.Get("SERVER_PRIVATE_KEY"))
	}
	if cfg.Get("SERVER_PUBLIC_KEY") != "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210" {
		t.Errorf("expected SERVER_PUBLIC_KEY from enc path via cfg.Get(), got %s", cfg.Get("SERVER_PUBLIC_KEY"))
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

	// 4. Bank client Mastercard fields
	if cfg.BankClient.BaseURL != "https://api.mastercard.com" {
		t.Errorf("expected BankClient BaseURL from MASTERCARD_BASE_URL, got %s", cfg.BankClient.BaseURL)
	}
	if cfg.Get("MASTERCARD_API_KEY") != "mc-api-key-xyz123" {
		t.Errorf("expected cfg.Get('MASTERCARD_API_KEY'), got %s", cfg.Get("MASTERCARD_API_KEY"))
	}
	if cfg.Get("MASTERCARD_CO_BRANDED_URL") != "https://cobranded.mastercard.com" {
		t.Errorf("expected cfg.Get('MASTERCARD_CO_BRANDED_URL'), got %s", cfg.Get("MASTERCARD_CO_BRANDED_URL"))
	}

	// 5. Custom key accessors
	if cfg.Get("DASHEN_SMS_URL") != "https://sms.dashen.bank/send" {
		t.Errorf("expected cfg.Get('DASHEN_SMS_URL'), got %s", cfg.Get("DASHEN_SMS_URL"))
	}
	if cfg.Get("APPROVE_SECRET") != "my-approval-secret-key" {
		t.Errorf("expected cfg.Get('APPROVE_SECRET'), got %s", cfg.Get("APPROVE_SECRET"))
	}
	if cfg.Get("SHEBAMILES_BASIC_AUTH") != "shebamiles-creds.tag" {
		t.Errorf("expected normalized SHEBAMILES_BASIC_AUTH, got %s", cfg.Get("SHEBAMILES_BASIC_AUTH"))
	}

	// 6. Direct struct binding matching superap-cards-ms LoadEnvironment
	type CardsLoadEnvironment struct {
		CardPort                  string  `mapstructure:"CARD_PORT"`
		PGUri                     string  `mapstructure:"PG_URI"`
		MongoUri                  string  `mapstructure:"MONGODB_URL"`
		MastercardBaseUrl         string  `mapstructure:"MASTERCARD_BASE_URL"`
		MastercardApiKey          string  `mapstructure:"MASTERCARD_API_KEY"`
		MaximumRequestCap         float64 `mapstructure:"MAXIMUM_REQUEST_CAP"`
		IssuanceFee               float64 `mapstructure:"ISSUANCE_FEE"`
		DashenSMSURL              string  `mapstructure:"DASHEN_SMS_URL"`
		ApproveSecret             string  `mapstructure:"APPROVE_SECRET"`
		ShebaMilesBasicAuth       string  `mapstructure:"SHEBAMILES_BASIC_AUTH"`
		PostgresDatabaseBasicAuth string  `mapstructure:"POSTGRES_DATABASE_BASICAUTH"`
		MastercardDB              string  `mapstructure:"MASTERCARD_DB"`
	}

	var cardsEnv CardsLoadEnvironment
	if err := cfg.Bind(&cardsEnv); err != nil {
		t.Fatalf("cfg.Bind failed: %v", err)
	}

	if cardsEnv.CardPort != "8085" {
		t.Errorf("expected cardsEnv.CardPort '8085', got %s", cardsEnv.CardPort)
	}
	if cardsEnv.MaximumRequestCap != 50000.5 {
		t.Errorf("expected cardsEnv.MaximumRequestCap 50000.5, got %f", cardsEnv.MaximumRequestCap)
	}
	if cardsEnv.IssuanceFee != 100.0 {
		t.Errorf("expected cardsEnv.IssuanceFee 100.0, got %f", cardsEnv.IssuanceFee)
	}
	if cardsEnv.ShebaMilesBasicAuth != "shebamiles-creds.tag" {
		t.Errorf("expected cardsEnv.ShebaMilesBasicAuth from fallback, got %s", cardsEnv.ShebaMilesBasicAuth)
	}
	if cardsEnv.MastercardDB != "superapp_cards_db" {
		t.Errorf("expected cardsEnv.MastercardDB from fallback, got %s", cardsEnv.MastercardDB)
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


