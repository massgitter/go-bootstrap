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
			Host:           "localhost",
			ConnectTimeout: 5 * time.Second,
		},
		Postgres: PostgresConfig{
			Host: "localhost",
			Port: 5432,
		},
		App: AppConfig{
			PostgresEnabled:  true,
			MongoEnabled:     true,
			PostgresDatabase: "superapp",
			MongoDatabase:    "test_db",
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
	if dsn := cfg.Postgres.DSN(cfg.App.PostgresDatabase); dsn != "host=localhost port=5432 dbname=superapp sslmode=disable" {
		t.Fatalf("unexpected DSN output: %s", dsn)
	}

	cfg.Postgres.Host = ""
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error on empty postgres host when postgres enabled, got nil")
	}
	cfg.Postgres.Host = "localhost"

	// When PostgresEnabled is false, empty postgres host MUST NOT cause an error
	cfgPostgresDisabled := cfg
	cfgPostgresDisabled.App.PostgresEnabled = false
	cfgPostgresDisabled.Postgres.Host = ""
	if err := cfgPostgresDisabled.Validate(); err != nil {
		t.Fatalf("expected valid config when postgres disabled, got error: %v", err)
	}

	cfg.Cache.Redis.Address = ""
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error on empty redis address, got nil")
	}
}

func TestLoadDirectEnv(t *testing.T) {
	os.Setenv("environment", "production")
	os.Setenv("shutdownTimeout", "15s")
	os.Setenv("http.readTimeout", "10s")
	os.Setenv("http.writeTimeout", "10s")
	os.Setenv("http.idleTimeout", "60s")
	os.Setenv("http.readHeaderTimeout", "2s")
	os.Setenv("http.maxRequestBodyBytes", "2097152")
	os.Setenv("auth.jwtSecret", "super-secret-key-1234567890123456")
	os.Setenv("auth.accessTokenTtl", "15m")
	os.Setenv("auth.refreshTokenTtl", "168h")
	os.Setenv("mongo.host", "test-cluster")
	os.Setenv("mongo.port", "27017")
	os.Setenv("mongo.database", "test_db")
	os.Setenv("mongo.connectTimeout", "10s")
	os.Setenv("postgres.host", "postgres-cluster")
	os.Setenv("postgres.port", "5432")
	os.Setenv("postgres.database", "postgres_db")
	os.Setenv("cache.redis.host", "redis-cluster")
	os.Setenv("cache.redis.dialTimeout", "5s")
	os.Setenv("cache.redis.readTimeout", "3s")
	os.Setenv("cache.redis.writeTimeout", "3s")
	defer os.Unsetenv("environment")
	defer os.Unsetenv("shutdownTimeout")
	defer os.Unsetenv("http.readTimeout")
	defer os.Unsetenv("http.writeTimeout")
	defer os.Unsetenv("http.idleTimeout")
	defer os.Unsetenv("http.readHeaderTimeout")
	defer os.Unsetenv("http.maxRequestBodyBytes")
	defer os.Unsetenv("auth.jwtSecret")
	defer os.Unsetenv("auth.accessTokenTtl")
	defer os.Unsetenv("auth.refreshTokenTtl")
	defer os.Unsetenv("mongo.host")
	defer os.Unsetenv("mongo.port")
	defer os.Unsetenv("mongo.database")
	defer os.Unsetenv("mongo.connectTimeout")
	defer os.Unsetenv("postgres.host")
	defer os.Unsetenv("postgres.port")
	defer os.Unsetenv("postgres.database")
	defer os.Unsetenv("cache.redis.host")
	defer os.Unsetenv("cache.redis.dialTimeout")
	defer os.Unsetenv("cache.redis.readTimeout")
	defer os.Unsetenv("cache.redis.writeTimeout")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.Environment != EnvironmentProduction {
		t.Fatalf("expected Environment production, got %q", cfg.Environment)
	}
	if cfg.Mongo.Host != "test-cluster" {
		t.Fatalf("expected Mongo Host 'test-cluster', got %q", cfg.Mongo.Host)
	}
	if cfg.Postgres.Host != "postgres-cluster" {
		t.Fatalf("expected Postgres Host 'postgres-cluster', got %q", cfg.Postgres.Host)
	}
	if cfg.Cache.Redis.Host != "redis-cluster" {
		t.Fatalf("expected Redis Host 'redis-cluster', got %q", cfg.Cache.Redis.Host)
	}
}

func TestLoadCleanVaultConfig(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get("X-Vault-Token")
		if token != "mock-vault-token" {
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte(`{"errors":["permission denied"]}`))
			return
		}

		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/secret/data/go-bootstrap":
			json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"data": map[string]any{
						"environment":     "production",
						"logLevel":        "INFO",
						"shutdownTimeout": "15s",
						"dashenSmsUrl":    "https://sms.dashen.bank/send",
						"http": map[string]any{
							"basePath":            "/v2.0/chatbirrapi",
							"servicePath":         "bootstrap",
							"readTimeout":         "10s",
							"writeTimeout":        "10s",
							"idleTimeout":         "60s",
							"readHeaderTimeout":   "2s",
							"maxRequestBodyBytes": 2097152,
						},
						"mongo": map[string]any{
							"host":           "mongo.bank.internal",
							"port":           "27017",
							"database":       "prod_mongo_db",
							"connectTimeout": "10s",
						},
						"postgres": map[string]any{
							"host":      "postgres.bank.internal",
							"port":      5432,
							"database":  "prod_pg_db",
							"basicAuth": "enc-pg-auth.tag",
						},
						"cache": map[string]any{
							"redis": map[string]any{
								"address":      "redis.bank.internal:6379",
								"dialTimeout":  "5s",
								"readTimeout":  "3s",
								"writeTimeout": "3s",
							},
						},
						"auth": map[string]any{
							"jwtSecret":       "prod-jwt-secret-key-01234567890123",
							"accessTokenTtl":  "15m",
							"refreshTokenTtl": "168h",
						},
						"crypto": map[string]any{
							"pwdSecretKey": "pwd-secret-32-byte-key-12345678",
							"pwdIv":        "pwd-iv-12-byte",
						},
					},
				},
			})
		case "/v1/secret/data/enc":
			json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]any{
					"data": map[string]any{
						"crypto": map[string]any{
							"pwdSecretKey": "pwd-secret-32-byte-key-12345678",
							"pwdIv":        "pwd-iv-12-byte",
						},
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
	t.Setenv("VAULT_PATH", "secret/data/go-bootstrap")
	t.Setenv("VAULT_ENCRYPTION_PATH", "secret/data/enc")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load from clean Vault failed: %v", err)
	}
	if cfg.Mongo.Host != "mongo.bank.internal" {
		t.Errorf("expected Mongo Host 'mongo.bank.internal', got %s", cfg.Mongo.Host)
	}
	if cfg.Postgres.Host != "postgres.bank.internal" {
		t.Errorf("expected Postgres host 'postgres.bank.internal', got %s", cfg.Postgres.Host)
	}
	if cfg.App.PostgresDatabase != "prod_pg_db" {
		t.Errorf("expected Postgres db 'prod_pg_db', got %s", cfg.App.PostgresDatabase)
	}
	if cfg.Postgres.EncryptedBasicAuth != "enc-pg-auth.tag" {
		t.Errorf("expected Postgres basicAuth 'enc-pg-auth.tag', got %s", cfg.Postgres.EncryptedBasicAuth)
	}
	if cfg.Crypto.PWDSecretKey != "pwd-secret-32-byte-key-12345678" {
		t.Errorf("expected PWDSecretKey, got %s", cfg.Crypto.PWDSecretKey)
	}
	if cfg.Auth.JWTSecret != "prod-jwt-secret-key-01234567890123" {
		t.Errorf("expected JWTSecret, got %s", cfg.Auth.JWTSecret)
	}
	if cfg.HTTP.BasePath != "/v2.0/chatbirrapi" {
		t.Errorf("expected BasePath '/v2.0/chatbirrapi', got %s", cfg.HTTP.BasePath)
	}
	if cfg.HTTP.ServicePath != "bootstrap" {
		t.Errorf("expected ServicePath 'bootstrap', got %s", cfg.HTTP.ServicePath)
	}
}

func TestCleanVaultMissingFieldsValidation(t *testing.T) {
	// Clean Vault secret missing required Mongo URI
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"data": map[string]any{
				"data": map[string]any{
					"environment": "production",
					"auth": map[string]any{
						"jwtSecret": "valid-jwt-secret-1234567890123456",
					},
					// Note: mongo section is missing!
				},
			},
		})
	}))
	defer server.Close()

	t.Setenv("VAULT_ADDR", server.URL)
	t.Setenv("VAULT_TOKEN", "test-token")
	t.Setenv("VAULT_PATH", "secret/data/invalid")
	t.Setenv("VAULT_ENCRYPTION_PATH", "")

	_, err := Load()
	if err == nil {
		t.Fatal("expected failure when Mongo config is missing in clean Vault secret, got nil")
	}
}

func TestMapstructureDecode(t *testing.T) {
	cleanData := map[string]any{
		"environment": "production",
		"mongo": map[string]any{
			"host":      "mongo.bank.internal",
			"port":      "27017",
			"database":  "prod_mongo_db",
			"basicAuth": "mongo_cipher.tag",
		},
		"postgres": map[string]any{
			"host":      "pg.bank.internal",
			"port":      5432,
			"database":  "prod_pg_db",
			"basicAuth": "pg_cipher.tag",
		},
		"cache": map[string]any{
			"redis": map[string]any{
				"host":      "redis.bank.internal",
				"port":      6379,
				"basicAuth": "redis_cipher.tag",
			},
		},
		"basicAuth": map[string]any{
			"basicAuth": "basic_cipher.tag",
		},
		"auth": map[string]any{
			"jwtSecret": "secret-jwt-123456",
		},
		"crypto": map[string]any{
			"pwdSecretKey": "pwd-secret-key-32bytes1234567890",
			"pwdIv":        "pwd-iv-12bytes",
		},
	}

	var cfg Config
	if err := Decode(cleanData, &cfg); err != nil {
		t.Fatalf("Decode failed: %v", err)
	}

	if cfg.App.MongoDatabase != "prod_mongo_db" {
		t.Errorf("expected Mongo.Database 'prod_mongo_db', got %s", cfg.App.MongoDatabase)
	}
	if cfg.Mongo.Host != "mongo.bank.internal" {
		t.Errorf("expected Mongo.Host 'mongo.bank.internal', got %s", cfg.Mongo.Host)
	}
	if cfg.Mongo.Port != "27017" {
		t.Errorf("expected Mongo.Port '27017', got %s", cfg.Mongo.Port)
	}
	if cfg.Mongo.EncryptedBasicAuth != "mongo_cipher.tag" {
		t.Errorf("expected Mongo.EncryptedBasicAuth 'mongo_cipher.tag', got %s", cfg.Mongo.EncryptedBasicAuth)
	}
	if cfg.App.PostgresDatabase != "prod_pg_db" {
		t.Errorf("expected Postgres.Database 'prod_pg_db', got %s", cfg.App.PostgresDatabase)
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
							"host":           "localhost",
							"port":           "27017",
							"basicAuth":      "mongo-cipher.tag",
						},
						"postgres": map[string]any{
							"host":      "localhost",
							"port":      5432,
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
	if cfg.App.MongoDatabase != "hulu_core" {
		t.Errorf("expected Mongo.Database 'hulu_core', got %s", cfg.App.MongoDatabase)
	}
	if cfg.Mongo.Host != "localhost" {
		t.Errorf("expected Mongo.Host 'localhost', got %s", cfg.Mongo.Host)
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
			Host:               "localhost",
			Port:               "27017",
			EncryptedBasicAuth: "encrypted-mongo-basicauth-token",
		},
		Postgres: PostgresConfig{
			Host:               "localhost",
			Port:               5432,
			EncryptedBasicAuth: "encrypted-pg-basicauth-token",
		},
		App: AppConfig{
			PostgresDatabase: "app_db",
			MongoDatabase:    "app_db",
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
	if redacted.Postgres.EncryptedBasicAuth != RedactedPlaceholder {
		t.Errorf("expected redacted Postgres basicAuth, got %s", redacted.Postgres.EncryptedBasicAuth)
	}
	if redacted.Cache.Redis.Password != RedactedPlaceholder {
		t.Errorf("expected redacted Redis password, got %s", redacted.Cache.Redis.Password)
	}
	if redacted.Cache.Redis.EncryptedBasicAuth != RedactedPlaceholder {
		t.Errorf("expected redacted Redis basicAuth, got %s", redacted.Cache.Redis.EncryptedBasicAuth)
	}
	if redacted.Mongo.EncryptedBasicAuth != RedactedPlaceholder {
		t.Errorf("expected redacted Mongo basicAuth, got %s", redacted.Mongo.EncryptedBasicAuth)
	}

	// 4. Test String() and GoString()
	str := rawCfg.String()
	goStr := rawCfg.GoString()
	for _, secret := range []string{
		"raw-jwt-secret-key-32-chars-long!",
		"raw-internal-sync-secret-value",
		"raw-pwd-secret-key-32-chars-long!",
		"raw-pwd-iv-12",
		"encrypted-pg-basicauth-token",
		"encrypted-mongo-basicauth-token",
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
		"encrypted-pg-basicauth-token",
		"encrypted-mongo-basicauth-token",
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
		"DASHEN_SMS_URL": "http://sms.bank.internal:8080",
		"sms.timeout":    "12s",
	}

	normalized := normalizeConfigInput(dotEnv)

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

func TestSMSURLDirectDecodingAndRedaction(t *testing.T) {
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

	if !strings.Contains(cfg.SMS.URL, "soaprequest-service") {
		t.Fatalf("expected SMS.URL to contain soaprequest-service, got: %s", cfg.SMS.URL)
	}

	redacted := cfg.Redacted()
	if strings.Contains(redacted.SMS.URL, "secretpass") {
		t.Errorf("expected sensitive password in SMS.URL to be redacted, got: %s", redacted.SMS.URL)
	}
	if !strings.Contains(redacted.SMS.URL, "******") {
		t.Errorf("expected '******' in redacted SMS.URL, got: %s", redacted.SMS.URL)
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
		"sms": map[string]any{
			"url": "http://sms.bank.internal:8080",
		},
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

	if cfg.SMS.URL != "http://sms.bank.internal:8080" {
		t.Errorf("expected SMS.URL 'http://sms.bank.internal:8080', got %q", cfg.SMS.URL)
	}
	if cfg.Cache.Memory.DefaultTTL != 10*time.Minute {
		t.Errorf("expected Cache.Memory.DefaultTTL 10m, got %v", cfg.Cache.Memory.DefaultTTL)
	}
}

func TestAuthConfigCommonAttributes(t *testing.T) {
	t.Run("nested auth config with common attributes", func(t *testing.T) {
		input := map[string]any{
			"auth": map[string]any{
				"jwtSecret":          "my-jwt-secret-key-12345",
				"sessionThreshold":   "15",
				"tempSessionTimeout": "30",
				"approveSecret":      "dGVzdC1hcHByb3ZlLXNlY3JldA==",
			},
		}

		var cfg Config
		if err := Decode(input, &cfg); err != nil {
			t.Fatalf("failed to decode: %v", err)
		}

		if cfg.Auth.SessionThreshold != "15" {
			t.Errorf("expected SessionThreshold '15', got %q", cfg.Auth.SessionThreshold)
		}
		if cfg.Auth.TempSessionTimeout != "30" {
			t.Errorf("expected TempSessionTimeout '30', got %q", cfg.Auth.TempSessionTimeout)
		}
		if cfg.Auth.ApproveSecret != "dGVzdC1hcHByb3ZlLXNlY3JldA==" {
			t.Errorf("expected ApproveSecret 'dGVzdC1hcHByb3ZlLXNlY3JldA==', got %q", cfg.Auth.ApproveSecret)
		}

		redacted := cfg.Redacted()
		if redacted.Auth.ApproveSecret != RedactedPlaceholder {
			t.Errorf("expected redacted ApproveSecret to be %q, got %q", RedactedPlaceholder, redacted.Auth.ApproveSecret)
		}
		if redacted.Auth.SessionThreshold != "15" {
			t.Errorf("expected unmasked SessionThreshold '15', got %q", redacted.Auth.SessionThreshold)
		}
	})

	t.Run("flat auth keys routing", func(t *testing.T) {
		input := map[string]any{
			"SESSION_THRESHOLD":   "20",
			"_TEMPSESSIONTIMEOUT": "45",
			"APPROVE_SECRET":      "dGVzdC1hcHByb3ZlLXNlY3JldC0y",
		}

		var cfg Config
		if err := Decode(input, &cfg); err != nil {
			t.Fatalf("failed to decode: %v", err)
		}

		if cfg.Auth.SessionThreshold != "20" {
			t.Errorf("expected SessionThreshold '20', got %q", cfg.Auth.SessionThreshold)
		}
		if cfg.Auth.TempSessionTimeout != "45" {
			t.Errorf("expected TempSessionTimeout '45', got %q", cfg.Auth.TempSessionTimeout)
		}
		if cfg.Auth.ApproveSecret != "dGVzdC1hcHByb3ZlLXNlY3JldC0y" {
			t.Errorf("expected ApproveSecret 'dGVzdC1hcHByb3ZlLXNlY3JldC0y', got %q", cfg.Auth.ApproveSecret)
		}
	})
}

func TestCryptoConfigKeys(t *testing.T) {
	input := map[string]any{
		"SERVER_PRIVATE_KEY": "0123456789abcdef0123456789abcdef",
		"SERVER_PUBLIC_KEY":  "fedcba9876543210fedcba9876543210",
	}

	var cfg Config
	if err := Decode(input, &cfg); err != nil {
		t.Fatalf("failed to decode: %v", err)
	}

	if cfg.Crypto.ServerPrivateKey != "0123456789abcdef0123456789abcdef" {
		t.Errorf("expected ServerPrivateKey match, got %q", cfg.Crypto.ServerPrivateKey)
	}
	if cfg.Crypto.ServerPublicKey != "fedcba9876543210fedcba9876543210" {
		t.Errorf("expected ServerPublicKey match, got %q", cfg.Crypto.ServerPublicKey)
	}

	redacted := cfg.Redacted()
	if redacted.Crypto.ServerPrivateKey != RedactedPlaceholder {
		t.Errorf("expected redacted ServerPrivateKey, got %q", redacted.Crypto.ServerPrivateKey)
	}
	if redacted.Crypto.ServerPublicKey != "fedcba9876543210fedcba9876543210" {
		t.Errorf("expected unmasked ServerPublicKey, got %q", redacted.Crypto.ServerPublicKey)
	}
}

func TestPushTokenConfig(t *testing.T) {
	t.Run("decode flat PUSH_TOKEN_* keys", func(t *testing.T) {
		input := map[string]any{
			"PUSH_TOKEN_TYPE":                   "service_account",
			"PUSH_TOKEN_PRIVATE_KEY":            "-----BEGIN PRIVATE KEY-----\\nMIIEvgIBADANBgkqhkiG9w0BAQEFAASC\\n-----END PRIVATE KEY-----\\n",
			"PUSH_TOKEN_PROJECT_ID":             "superapp-dashen-prod",
			"PUSH_TOKEN_PRIVATE_KEY_ID":         "key-id-9988",
			"PUSH_TOKEN_CLIENT_EMAIL":           "fcm-sender@superapp-dashen-prod.iam.gserviceaccount.com",
			"PUSH_TOKEN_CLIENT_ID":              "client-id-12345",
			"PUSH_TOKEN_AUTH_URI":               "https://accounts.google.com/o/oauth2/auth",
			"PUSH_TOKEN_TOKEN_URI":              "https://oauth2.googleapis.com/token",
			"PUSH_TOKEN_AUTH_PROVIDER_CERT_URL": "https://www.googleapis.com/oauth2/v1/certs",
			"PUSH_TOKEN_CLIENT_CERT_URL":        "https://www.googleapis.com/robot/v1/metadata/x509/fcm-sender%40superapp-dashen-prod.iam.gserviceaccount.com",
			"PUSH_TOKEN_UNIVERSE_DOMAIN":        "googleapis.com",
		}

		var cfg Config
		if err := Decode(input, &cfg); err != nil {
			t.Fatalf("failed to decode: %v", err)
		}

		if cfg.PushToken.PushTokenType != "service_account" {
			t.Errorf("expected PushToken.PushTokenType service_account, got %q", cfg.PushToken.PushTokenType)
		}
		if cfg.PushToken.PushTokenProjectId != "superapp-dashen-prod" {
			t.Errorf("expected PushTokenProjectId superapp-dashen-prod, got %q", cfg.PushToken.PushTokenProjectId)
		}
		if cfg.PushToken.PushTokenClientEmail != "fcm-sender@superapp-dashen-prod.iam.gserviceaccount.com" {
			t.Errorf("expected PushTokenClientEmail fcm-sender@superapp-dashen-prod.iam.gserviceaccount.com, got %q", cfg.PushToken.PushTokenClientEmail)
		}
		if !cfg.PushToken.IsConfigured() {
			t.Errorf("expected IsConfigured() to be true")
		}

		formattedKey := cfg.PushToken.FormattedPrivateKey()
		if strings.Contains(formattedKey, "\\n") {
			t.Errorf("expected FormattedPrivateKey to replace escaped newlines, got: %s", formattedKey)
		}
		if !strings.Contains(formattedKey, "\n-----END PRIVATE KEY-----") {
			t.Errorf("expected FormattedPrivateKey to contain actual newlines")
		}

		saJSON, err := cfg.PushToken.ServiceAccountJSON()
		if err != nil {
			t.Fatalf("ServiceAccountJSON failed: %v", err)
		}
		var parsed map[string]string
		if err := json.Unmarshal(saJSON, &parsed); err != nil {
			t.Fatalf("unmarshal ServiceAccountJSON: %v", err)
		}
		if parsed["project_id"] != "superapp-dashen-prod" {
			t.Errorf("expected project_id in JSON, got %q", parsed["project_id"])
		}
		if parsed["client_email"] != "fcm-sender@superapp-dashen-prod.iam.gserviceaccount.com" {
			t.Errorf("expected client_email in JSON, got %q", parsed["client_email"])
		}

		redacted := cfg.Redacted()
		if redacted.PushToken.PushTokenPrivateKey != "[REDACTED]" {
			t.Errorf("expected PushTokenPrivateKey to be redacted, got %q", redacted.PushToken.PushTokenPrivateKey)
		}
		if redacted.PushToken.PushTokenClientEmail != "fcm-sender@superapp-dashen-prod.iam.gserviceaccount.com" {
			t.Errorf("expected PushTokenClientEmail to survive redaction, got %q", redacted.PushToken.PushTokenClientEmail)
		}
	})

	t.Run("decode nested pushToken section", func(t *testing.T) {
		input := map[string]any{
			"pushToken": map[string]any{
				"pushTokenType":        "service_account",
				"pushTokenPrivateKey":  "secret-key",
				"pushTokenProjectId":   "project-123",
				"pushTokenClientEmail": "test@project-123.iam.gserviceaccount.com",
			},
		}

		var cfg Config
		if err := Decode(input, &cfg); err != nil {
			t.Fatalf("failed to decode: %v", err)
		}

		if cfg.PushToken.PushTokenProjectId != "project-123" {
			t.Errorf("expected PushTokenProjectId project-123, got %q", cfg.PushToken.PushTokenProjectId)
		}
		if cfg.PushToken.PushTokenPrivateKey != "secret-key" {
			t.Errorf("expected PushTokenPrivateKey secret-key, got %q", cfg.PushToken.PushTokenPrivateKey)
		}
	})
}

func TestServiceSpecificDatabaseConfig(t *testing.T) {
	t.Run("decode nested app database section", func(t *testing.T) {
		input := map[string]any{
			"app": map[string]any{
				"port":             "8080",
				"servicePath":      "item",
				"postgresDatabase": "app_pg_db",
				"mongoDatabase":    "app_mongo_db",
			},
		}

		normalized := normalizeConfigInput(input)
		var cfg Config
		if err := Decode(normalized, &cfg); err != nil {
			t.Fatalf("failed to decode: %v", err)
		}

		if cfg.App.PostgresDatabase != "app_pg_db" {
			t.Errorf("expected App.PostgresDatabase 'app_pg_db', got %q", cfg.App.PostgresDatabase)
		}
		if cfg.App.MongoDatabase != "app_mongo_db" {
			t.Errorf("expected App.MongoDatabase 'app_mongo_db', got %q", cfg.App.MongoDatabase)
		}
	})

	t.Run("explicit postgresDatabase in app", func(t *testing.T) {
		input := map[string]any{
			"app": map[string]any{
				"postgresDatabase": "explicit_pg_db",
				"mongoDatabase":    "explicit_mongo_db",
			},
		}

		normalized := normalizeConfigInput(input)
		var cfg Config
		if err := Decode(normalized, &cfg); err != nil {
			t.Fatalf("failed to decode: %v", err)
		}

		if cfg.App.PostgresDatabase != "explicit_pg_db" {
			t.Errorf("expected App.PostgresDatabase 'explicit_pg_db', got %q", cfg.App.PostgresDatabase)
		}
		if cfg.App.MongoDatabase != "explicit_mongo_db" {
			t.Errorf("expected App.MongoDatabase 'explicit_mongo_db', got %q", cfg.App.MongoDatabase)
		}
	})

	t.Run("flat database env vars route to app and platform", func(t *testing.T) {
		input := map[string]any{
			"DATABASE_NAME":  "flat_pg_db",
			"MONGO_DATABASE": "flat_mongo_db",
		}

		normalized := normalizeConfigInput(input)
		var cfg Config
		if err := Decode(normalized, &cfg); err != nil {
			t.Fatalf("failed to decode: %v", err)
		}

		if cfg.App.PostgresDatabase != "flat_pg_db" {
			t.Errorf("expected App.PostgresDatabase 'flat_pg_db', got %q", cfg.App.PostgresDatabase)
		}
		if cfg.App.MongoDatabase != "flat_mongo_db" {
			t.Errorf("expected App.MongoDatabase 'flat_mongo_db', got %q", cfg.App.MongoDatabase)
		}
	})

	t.Run("service-specific and infrastructure enabled flags synchronization", func(t *testing.T) {
		input := map[string]any{
			"app": map[string]any{
				"postgresEnabled": true,
				"mongoEnabled":    false,
			},
		}

		normalized := normalizeConfigInput(input)
		var cfg Config
		if err := Decode(normalized, &cfg); err != nil {
			t.Fatalf("failed to decode: %v", err)
		}

		if !cfg.App.PostgresEnabled {
			t.Errorf("expected App.PostgresEnabled true, got false")
		}
		if cfg.App.MongoEnabled {
			t.Errorf("expected App.MongoEnabled false, got true")
		}
	})

	t.Run("legacy nested postgres.enabled and mongo.enabled routing to app", func(t *testing.T) {
		input := map[string]any{
			"postgres": map[string]any{
				"enabled": true,
			},
			"mongo": map[string]any{
				"enabled": false,
			},
		}

		normalized := normalizeConfigInput(input)
		var cfg Config
		if err := Decode(normalized, &cfg); err != nil {
			t.Fatalf("failed to decode: %v", err)
		}

		if !cfg.App.PostgresEnabled {
			t.Errorf("expected App.PostgresEnabled true normalized from postgres.enabled, got false")
		}
		if cfg.App.MongoEnabled {
			t.Errorf("expected App.MongoEnabled false normalized from mongo.enabled, got true")
		}
	})

	t.Run("flat environment variables for database enabled routing", func(t *testing.T) {
		input := map[string]any{
			"POSTGRES_ENABLED": "true",
			"MONGO_ENABLED":    "true",
		}

		normalized := normalizeConfigInput(input)
		var cfg Config
		if err := Decode(normalized, &cfg); err != nil {
			t.Fatalf("failed to decode: %v", err)
		}

		if !cfg.App.PostgresEnabled {
			t.Errorf("expected App.PostgresEnabled true, got false")
		}
		if !cfg.App.MongoEnabled {
			t.Errorf("expected App.MongoEnabled true, got false")
		}
	})
}

func TestBankAndCollectionsConfig(t *testing.T) {
	t.Run("no default collections without explicit config", func(t *testing.T) {
		var cfg Config

		if cfg.Collections.Users != "" {
			t.Errorf("expected empty Collections.Users, got %q", cfg.Collections.Users)
		}
		if cfg.Collections.LinkedAccounts != "" {
			t.Errorf("expected empty Collections.LinkedAccounts, got %q", cfg.Collections.LinkedAccounts)
		}
		if cfg.Collections.Notifications != "" {
			t.Errorf("expected empty Collections.Notifications, got %q", cfg.Collections.Notifications)
		}
	})

	t.Run("decode nested bank and collections", func(t *testing.T) {
		input := map[string]any{
			"bank": map[string]any{
				"baseUrl":       "https://bank.example.com/api",
				"tokenUrl":      "https://bank.example.com/oauth/token",
				"clientId":      "test-client-id",
				"clientSecret":  "top-secret-client-secret",
				"institutionId": "09049620559",
				"scope":         "custom_scope",
			},
			"collections": map[string]any{
				"users":          "custom_users",
				"linkedAccounts": "custom_linked_accounts",
				"notifications":  "custom_notifications",
			},
		}

		normalized := normalizeConfigInput(input)
		var cfg Config
		if err := Decode(normalized, &cfg); err != nil {
			t.Fatalf("failed to decode: %v", err)
		}

		if cfg.Bank.BaseURL != "https://bank.example.com/api" {
			t.Errorf("unexpected BaseURL: %q", cfg.Bank.BaseURL)
		}
		if cfg.Bank.ClientID != "test-client-id" {
			t.Errorf("unexpected ClientID: %q", cfg.Bank.ClientID)
		}
		if cfg.Bank.ClientSecret != "top-secret-client-secret" {
			t.Errorf("unexpected ClientSecret: %q", cfg.Bank.ClientSecret)
		}
		if cfg.Bank.InstitutionID != "09049620559" {
			t.Errorf("unexpected InstitutionID: %q", cfg.Bank.InstitutionID)
		}
		if cfg.Bank.Scope != "custom_scope" {
			t.Errorf("unexpected Scope: %q", cfg.Bank.Scope)
		}
		if cfg.Collections.Users != "custom_users" {
			t.Errorf("unexpected Users collection: %q", cfg.Collections.Users)
		}
		if cfg.Collections.LinkedAccounts != "custom_linked_accounts" {
			t.Errorf("unexpected LinkedAccounts collection: %q", cfg.Collections.LinkedAccounts)
		}
		if cfg.Collections.Notifications != "custom_notifications" {
			t.Errorf("unexpected Notifications collection: %q", cfg.Collections.Notifications)
		}

		// Redaction check
		redacted := cfg.Redacted()
		if redacted.Bank.ClientSecret != RedactedPlaceholder {
			t.Errorf("expected redacted ClientSecret %q, got %q", RedactedPlaceholder, redacted.Bank.ClientSecret)
		}
	})

	t.Run("flat environment variables normalization", func(t *testing.T) {
		input := map[string]any{
			"BANK_BASE_URL":              "https://bank-flat.example.com",
			"BANK_TOKEN_URL":             "https://bank-flat.example.com/token",
			"BANK_CLIENT_ID":             "flat-client-id",
			"BANK_CLIENT_SECRET":         "flat-secret",
			"BANK_INSTITUTION_ID":        "flat-inst",
			"BANK_SCOPE":                 "flat-scope",
			"USERS_COLLECTION":           "flat_users",
			"LINKED_ACCOUNTS_COLLECTION": "flat_linked_accounts",
			"NOTIFICATION_COLLECTION":    "flat_notifications",
		}

		normalized := normalizeConfigInput(input)
		var cfg Config
		if err := Decode(normalized, &cfg); err != nil {
			t.Fatalf("failed to decode: %v", err)
		}

		if cfg.Bank.BaseURL != "https://bank-flat.example.com" {
			t.Errorf("unexpected BaseURL: %q", cfg.Bank.BaseURL)
		}
		if cfg.Bank.ClientID != "flat-client-id" {
			t.Errorf("unexpected ClientID: %q", cfg.Bank.ClientID)
		}
		if cfg.Bank.ClientSecret != "flat-secret" {
			t.Errorf("unexpected ClientSecret: %q", cfg.Bank.ClientSecret)
		}
		if cfg.Collections.Users != "flat_users" {
			t.Errorf("unexpected Users collection: %q", cfg.Collections.Users)
		}
		if cfg.Collections.LinkedAccounts != "flat_linked_accounts" {
			t.Errorf("unexpected LinkedAccounts collection: %q", cfg.Collections.LinkedAccounts)
		}
		if cfg.Collections.Notifications != "flat_notifications" {
			t.Errorf("unexpected Notifications collection: %q", cfg.Collections.Notifications)
		}
	})
}

