// Package config loads and validates this service's configuration.
// Supports loading from HashiCorp Vault (recommended for production/enterprise deployments)
// or directly from environment variables / .env (for local development and testing).
package config

import (
	"bufio"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"os"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/go-viper/mapstructure/v2"
)

const (
	defaultEnvPath   = ".env"
	vaultAddrKey     = "VAULT_ADDR"
	vaultTokenKey    = "VAULT_TOKEN"
	vaultPathKey     = "VAULT_PATH"
	vaultAuthKey     = "VAULT_AUTH_METHOD"
	vaultRoleIDKey   = "VAULT_APPROLE_ROLE_ID"
	vaultSecretIDKey = "VAULT_APPROLE_SECRET_ID"
)

var vaultHTTPClient = &http.Client{
	Timeout: 15 * time.Second,
	Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	},
}

type Config struct {
	Environment     Environment     `mapstructure:"NODE_ENV"`
	LogLevel        slog.Level      `mapstructure:"LOG_LEVEL"`
	ShutdownTimeout time.Duration   `mapstructure:"SHUTDOWN_TIMEOUT"`
	HTTP            HTTPConfig      `mapstructure:",squash"`
	Mongo           MongoConfig     `mapstructure:",squash"`
	Postgres        PostgresConfig  `mapstructure:",squash"`
	Auth            AuthConfig      `mapstructure:",squash"`
	BasicAuth       BasicAuthConfig `mapstructure:",squash"`
	Cache           CacheConfig     `mapstructure:",squash"`
	Crypto          CryptoConfig    `mapstructure:",squash"`
	Vault           VaultConfig     `mapstructure:",squash"`
}

type BasicAuthConfig struct {
	EncryptedAuth string `mapstructure:"BASIC_BASICAUTH"`
}

type HTTPConfig struct {
	BasePath            string        `mapstructure:"HTTP_BASE_PATH"`
	Host                string        `mapstructure:"HTTP_HOST"`
	Port                int           `mapstructure:"HTTP_PORT"`
	ReadTimeout         time.Duration `mapstructure:"HTTP_READ_TIMEOUT"`
	WriteTimeout        time.Duration `mapstructure:"HTTP_WRITE_TIMEOUT"`
	IdleTimeout         time.Duration `mapstructure:"HTTP_IDLE_TIMEOUT"`
	ReadHeaderTimeout   time.Duration `mapstructure:"HTTP_READ_HEADER_TIMEOUT"`
	AllowedOrigins      []string      `mapstructure:"HTTP_ALLOWED_ORIGINS"`
	MaxRequestBodyBytes int64         `mapstructure:"HTTP_MAX_REQUEST_BODY_BYTES"`
	RateLimitPerMinute  int           `mapstructure:"HTTP_RATE_LIMIT_PER_MINUTE"`
}

func (c HTTPConfig) Address() string {
	return fmt.Sprintf("%s:%d", c.Host, c.Port)
}

type MongoConfig struct {
	URI                    string        `mapstructure:"MONGODB_URL"`
	Database               string        `mapstructure:"MONGODB_DBNAME"`
	Host                   string        `mapstructure:"MONGODB_HOST"`
	Port                   string        `mapstructure:"MONGODB_PORT"`
	EncryptedBasicAuth     string        `mapstructure:"MONGODB_BASICAUTH"`
	AuthSource             string        `mapstructure:"MONGODB_AUTHSOURCE"`
	Options                string        `mapstructure:"MONGODB_OPTIONS"`
	ConnectTimeout         time.Duration `mapstructure:"MONGO_CONNECT_TIMEOUT"`
	Timeout                time.Duration `mapstructure:"MONGO_TIMEOUT"`
	ServerSelectionTimeout time.Duration `mapstructure:"MONGO_SERVER_SELECTION_TIMEOUT"`
	HeartbeatInterval      time.Duration `mapstructure:"MONGO_HEARTBEAT_INTERVAL"`
	MaxPoolSize            uint64        `mapstructure:"MONGO_MAX_POOL_SIZE"`
	MinPoolSize            uint64        `mapstructure:"MONGO_MIN_POOL_SIZE"`
}

type AuthConfig struct {
	JWTSecret          string        `mapstructure:"_JWTSECRET"`
	AccessTokenTTL     time.Duration `mapstructure:"AUTH_ACCESS_TOKEN_TTL"`
	RefreshTokenTTL    time.Duration `mapstructure:"AUTH_REFRESH_TOKEN_TTL"`
	InternalSyncSecret string        `mapstructure:"AUTH_INTERNAL_SYNC_SECRET"`
}

type CacheConfig struct {
	Redis  RedisConfig  `mapstructure:",squash"`
	Memory MemoryConfig `mapstructure:",squash"`
}

type RedisConfig struct {
	Address            string        `mapstructure:"CACHE_REDIS_ADDRESS"`
	Host               string        `mapstructure:"REDIS_HOST"`
	Port               int           `mapstructure:"REDIS_PORT"`
	Password           string        `mapstructure:"REDIS_PASSWORD"`
	EncryptedBasicAuth string        `mapstructure:"REDIS_BASICAUTH"`
	SentinelEnabled    bool          `mapstructure:"REDIS_SENTINEL_ENABLED"`
	MasterName         string        `mapstructure:"REDIS_MASTER_NAME"`
	SentinelAddrs      []string      `mapstructure:"REDIS_SENTINEL_ADDRS"`
	DB                 int           `mapstructure:"REDIS_DB"`
	DialTimeout        time.Duration `mapstructure:"REDIS_DIAL_TIMEOUT"`
	ReadTimeout        time.Duration `mapstructure:"REDIS_READ_TIMEOUT"`
	WriteTimeout       time.Duration `mapstructure:"REDIS_WRITE_TIMEOUT"`
}

func (r RedisConfig) EffectiveAddress() string {
	if r.Address != "" {
		return r.Address
	}
	if r.Host != "" {
		port := r.Port
		if port == 0 {
			port = 6379
		}
		return fmt.Sprintf("%s:%d", r.Host, port)
	}
	return "localhost:6379"
}

type MemoryConfig struct {
	Enabled    bool          `mapstructure:"CACHE_MEMORY_ENABLED"`
	DefaultTTL time.Duration `mapstructure:"CACHE_MEMORY_DEFAULT_TTL"`
	MaxEntries int           `mapstructure:"CACHE_MEMORY_MAX_ENTRIES"`
}

type VaultConfig struct {
	Address              string `mapstructure:"VAULT_ADDR"`
	Path                 string `mapstructure:"VAULT_PATH"`
	EncryptionPath       string `mapstructure:"VAULT_ENCRYPTION_PATH"`
	AuthenticationMethod string `mapstructure:"VAULT_AUTH_METHOD"`
	Token                string `mapstructure:"VAULT_TOKEN"`
	AppRoleRoleID        string `mapstructure:"VAULT_APPROLE_ROLE_ID"`
	AppRoleSecretID      string `mapstructure:"VAULT_APPROLE_SECRET_ID"`
}

type PostgresConfig struct {
	URI                string        `mapstructure:"PG_URI"`
	Host               string        `mapstructure:"POSTGRES_DATABASE_HOST"`
	Port               int           `mapstructure:"POSTGRES_DATABASE_PORT"`
	User               string        `mapstructure:"POSTGRES_DATABASE_USER"`
	Password           string        `mapstructure:"POSTGRES_DATABASE_PASSWORD"`
	Database           string        `mapstructure:"POSTGRES_DATABASE_NAME"`
	SSLMode            string        `mapstructure:"POSTGRES_SSLMODE"`
	EncryptedBasicAuth string        `mapstructure:"POSTGRES_DATABASE_BASICAUTH"`
	Options            string        `mapstructure:"POSTGRES_OPTIONS"`
	MaxOpenConns       int           `mapstructure:"DB_MAX_OPEN_CONNS"`
	MaxIdleConns       int           `mapstructure:"DB_MAX_IDLE_CONNS"`
	ConnMaxLifetime    time.Duration `mapstructure:"DB_CONN_MAX_LIFETIME"`
	ConnMaxIdleTime    time.Duration `mapstructure:"DB_CONN_MAX_IDLE_TIME"`
}

func (p PostgresConfig) DSN() string {
	if p.URI != "" {
		uri := p.URI
		if p.Database != "" {
			uri = strings.Replace(uri, "[PG_DB]", p.Database, 1)
		}
		return uri
	}
	ssl := p.SSLMode
	if ssl == "" {
		ssl = "disable"
	}
	dsn := fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
		p.Host, p.Port, p.User, p.Password, p.Database, ssl)
	if p.Options != "" {
		dsn += " " + p.Options
	}
	return dsn
}

type CryptoConfig struct {
	PWDSecretKey string `mapstructure:"PWDSecretKey"`
	PWDiv        string `mapstructure:"PWDiv"`
}

// Load builds and validates the service configuration.
// If VAULT_PATH (or VAULT_PATH_CARD / VAULT_PATH_LC / VAULT_PATH_CLW) is set, config is loaded from Vault.
// Otherwise, it loads from process environment and .env.
func Load() (*Config, error) {
	dotEnvValues, _ := parseOptionalDotEnvFile(defaultEnvPath)

	vaultPath := resolveFirst(dotEnvValues, vaultPathKey, "VAULT_PATH_CARD", "VAULT_PATH_LC", "VAULT_PATH_CLW")
	if vaultPath != "" {
		bootstrap, err := loadVaultBootstrapConfig(dotEnvValues)
		if err != nil {
			return nil, err
		}
		return loadConfigFromVault(bootstrap, dotEnvValues)
	}

	envMap := make(map[string]string)
	for k, v := range dotEnvValues {
		envMap[k] = v
	}
	for _, entry := range os.Environ() {
		parts := strings.SplitN(entry, "=", 2)
		if len(parts) == 2 && parts[1] != "" {
			envMap[parts[0]] = parts[1]
		}
	}
	return buildConfigFromMap(envMap, vaultBootstrapConfig{})
}

func (c Config) Validate() error {
	var problems []string

	if _, err := ParseEnvironment(c.Environment.String()); err != nil {
		problems = append(problems, err.Error())
	}
	if strings.TrimSpace(c.HTTP.Host) == "" {
		problems = append(problems, "http host must not be empty")
	}
	if c.HTTP.BasePath != "" && !strings.HasPrefix(c.HTTP.BasePath, "/") {
		problems = append(problems, "http base path must start with / when set")
	}
	if c.HTTP.Port < 1 || c.HTTP.Port > 65535 {
		problems = append(problems, "http port must be between 1 and 65535")
	}
	if c.ShutdownTimeout <= 0 {
		problems = append(problems, "shutdown timeout must be greater than zero")
	}
	if c.HTTP.ReadTimeout <= 0 || c.HTTP.WriteTimeout <= 0 || c.HTTP.IdleTimeout <= 0 || c.HTTP.ReadHeaderTimeout <= 0 {
		problems = append(problems, "http timeouts must be greater than zero")
	}
	if strings.TrimSpace(c.Mongo.URI) == "" && strings.TrimSpace(c.Mongo.Host) == "" {
		problems = append(problems, "mongo uri or host must not be empty")
	}
	if strings.TrimSpace(c.Mongo.Database) == "" {
		problems = append(problems, "mongo database must not be empty")
	}
	if c.Mongo.ConnectTimeout <= 0 {
		problems = append(problems, "mongo connect timeout must be greater than zero")
	}
	if strings.TrimSpace(c.Auth.JWTSecret) == "" {
		problems = append(problems, "auth jwtSecret must not be empty")
	}
	if c.Auth.AccessTokenTTL <= 0 {
		problems = append(problems, "auth access token ttl must be greater than zero")
	}
	if c.Auth.RefreshTokenTTL <= 0 {
		problems = append(problems, "auth refresh token ttl must be greater than zero")
	}
	if c.HTTP.MaxRequestBodyBytes <= 0 {
		problems = append(problems, "http max request body bytes must be greater than zero")
	}
	if c.HTTP.RateLimitPerMinute < 0 {
		problems = append(problems, "http rate limit per minute must not be negative")
	}

	if strings.TrimSpace(c.Cache.Redis.Address) == "" && strings.TrimSpace(c.Cache.Redis.Host) == "" && len(c.Cache.Redis.SentinelAddrs) == 0 {
		problems = append(problems, "cache.redis.address or cache.redis.host must be set")
	}
	if c.Cache.Redis.DB < 0 {
		problems = append(problems, "cache.redis.db must not be negative")
	}
	if c.Cache.Redis.DialTimeout <= 0 || c.Cache.Redis.ReadTimeout <= 0 || c.Cache.Redis.WriteTimeout <= 0 {
		problems = append(problems, "cache.redis timeouts must be greater than zero")
	}
	if c.Cache.Memory.Enabled {
		if c.Cache.Memory.DefaultTTL <= 0 {
			problems = append(problems, "cache.memory.defaultTTL must be greater than zero when enabled")
		}
		if c.Cache.Memory.MaxEntries <= 0 {
			problems = append(problems, "cache.memory.maxEntries must be greater than zero when enabled")
		}
	}

	if strings.TrimSpace(c.Postgres.URI) == "" {
		if strings.TrimSpace(c.Postgres.Host) == "" {
			problems = append(problems, "postgres.host must be set when uri is not provided")
		}
		if c.Postgres.Port <= 0 {
			problems = append(problems, "postgres.port must be positive when uri is not provided")
		}
		if strings.TrimSpace(c.Postgres.User) == "" && strings.TrimSpace(c.Postgres.EncryptedBasicAuth) == "" {
			problems = append(problems, "postgres.user or postgres.encryptedBasicAuth must be set when uri is not provided")
		}
		if strings.TrimSpace(c.Postgres.Database) == "" {
			problems = append(problems, "postgres.database must be set when uri is not provided")
		}
	}

	if len(problems) > 0 {
		return fmt.Errorf("invalid configuration: %s", strings.Join(problems, "; "))
	}
	return nil
}

func buildConfigFromMap(m map[string]string, bootstrap vaultBootstrapConfig) (*Config, error) {
	normalizeAliases(m)

	var cfg Config
	if err := Decode(m, &cfg); err != nil {
		return nil, fmt.Errorf("decode config: %w", err)
	}

	applyDefaults(&cfg)

	if bootstrap.Address != "" {
		cfg.Vault = VaultConfig{
			Address:              bootstrap.Address,
			Path:                 bootstrap.Path,
			EncryptionPath:       bootstrap.EncryptionPath,
			AuthenticationMethod: bootstrap.Authentication,
			Token:                bootstrap.Token,
			AppRoleRoleID:        bootstrap.AppRoleRoleID,
			AppRoleSecretID:      bootstrap.AppRoleSecretID,
		}
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func applyDefaults(c *Config) {
	if c.Environment == "" {
		c.Environment = EnvironmentDevelopment
	}
	if c.ShutdownTimeout == 0 {
		c.ShutdownTimeout = 15 * time.Second
	}

	// HTTP Defaults
	c.HTTP.Host = strings.TrimSpace(c.HTTP.Host)
	if c.HTTP.Host == "" {
		c.HTTP.Host = "0.0.0.0"
	}
	if c.HTTP.Port == 0 {
		c.HTTP.Port = 8080
	}
	if c.HTTP.ReadTimeout == 0 {
		c.HTTP.ReadTimeout = 10 * time.Second
	}
	if c.HTTP.WriteTimeout == 0 {
		c.HTTP.WriteTimeout = 10 * time.Second
	}
	if c.HTTP.IdleTimeout == 0 {
		c.HTTP.IdleTimeout = 60 * time.Second
	}
	if c.HTTP.ReadHeaderTimeout == 0 {
		c.HTTP.ReadHeaderTimeout = 2 * time.Second
	}
	if c.HTTP.MaxRequestBodyBytes <= 0 {
		c.HTTP.MaxRequestBodyBytes = 2 << 20 // 2 MiB default
	}
	if c.HTTP.RateLimitPerMinute <= 0 {
		c.HTTP.RateLimitPerMinute = 600
	}
	c.HTTP.BasePath = normalizeBasePath(c.HTTP.BasePath)

	// Mongo Defaults
	c.Mongo.URI = strings.TrimSpace(c.Mongo.URI)
	c.Mongo.Database = strings.TrimSpace(c.Mongo.Database)
	c.Mongo.Host = strings.TrimSpace(c.Mongo.Host)
	c.Mongo.Port = strings.TrimSpace(c.Mongo.Port)
	c.Mongo.EncryptedBasicAuth = strings.TrimSpace(c.Mongo.EncryptedBasicAuth)
	c.Mongo.AuthSource = strings.TrimSpace(c.Mongo.AuthSource)
	c.Mongo.Options = strings.TrimSpace(c.Mongo.Options)
	if c.Mongo.ConnectTimeout == 0 {
		c.Mongo.ConnectTimeout = 10 * time.Second
	}
	if c.Mongo.Timeout == 0 {
		c.Mongo.Timeout = 45 * time.Second
	}
	if c.Mongo.ServerSelectionTimeout == 0 {
		c.Mongo.ServerSelectionTimeout = 5 * time.Second
	}
	if c.Mongo.HeartbeatInterval == 0 {
		c.Mongo.HeartbeatInterval = 10 * time.Second
	}
	if c.Mongo.MaxPoolSize == 0 {
		c.Mongo.MaxPoolSize = 50
	}
	if c.Mongo.MinPoolSize == 0 {
		c.Mongo.MinPoolSize = 5
	}

	// Auth Defaults
	c.Auth.JWTSecret = strings.TrimSpace(c.Auth.JWTSecret)
	if c.Auth.AccessTokenTTL == 0 {
		c.Auth.AccessTokenTTL = 15 * time.Minute
	}
	if c.Auth.RefreshTokenTTL == 0 {
		c.Auth.RefreshTokenTTL = 7 * 24 * time.Hour
	}

	// Postgres Defaults
	c.Postgres.URI = strings.TrimSpace(c.Postgres.URI)
	c.Postgres.Host = strings.TrimSpace(c.Postgres.Host)
	c.Postgres.User = strings.TrimSpace(c.Postgres.User)
	c.Postgres.Database = strings.TrimSpace(c.Postgres.Database)
	c.Postgres.SSLMode = strings.TrimSpace(c.Postgres.SSLMode)
	c.Postgres.EncryptedBasicAuth = strings.TrimSpace(c.Postgres.EncryptedBasicAuth)
	c.Postgres.Options = strings.TrimSpace(c.Postgres.Options)
	if c.Postgres.Port == 0 {
		c.Postgres.Port = 5432
	}
	if c.Postgres.SSLMode == "" {
		c.Postgres.SSLMode = "disable"
	}
	if c.Postgres.MaxOpenConns == 0 {
		c.Postgres.MaxOpenConns = 25
	}
	if c.Postgres.MaxIdleConns == 0 {
		c.Postgres.MaxIdleConns = 10
	}
	if c.Postgres.ConnMaxLifetime == 0 {
		c.Postgres.ConnMaxLifetime = 15 * time.Minute
	}
	if c.Postgres.ConnMaxIdleTime == 0 {
		c.Postgres.ConnMaxIdleTime = 5 * time.Minute
	}

	// BasicAuth Defaults
	c.BasicAuth.EncryptedAuth = strings.TrimSpace(c.BasicAuth.EncryptedAuth)

	// Redis Defaults
	c.Cache.Redis.Address = strings.TrimSpace(c.Cache.Redis.Address)
	c.Cache.Redis.Host = strings.TrimSpace(c.Cache.Redis.Host)
	c.Cache.Redis.EncryptedBasicAuth = strings.TrimSpace(c.Cache.Redis.EncryptedBasicAuth)
	c.Cache.Redis.MasterName = strings.TrimSpace(c.Cache.Redis.MasterName)
	if c.Cache.Redis.Port == 0 {
		c.Cache.Redis.Port = 6379
	}
	if c.Cache.Redis.DialTimeout == 0 {
		c.Cache.Redis.DialTimeout = 5 * time.Second
	}
	if c.Cache.Redis.ReadTimeout == 0 {
		c.Cache.Redis.ReadTimeout = 3 * time.Second
	}
	if c.Cache.Redis.WriteTimeout == 0 {
		c.Cache.Redis.WriteTimeout = 3 * time.Second
	}
	if strings.Contains(c.Cache.Redis.Host, ",") {
		c.Cache.Redis.SentinelEnabled = true
	}
	if c.Cache.Redis.SentinelEnabled && c.Cache.Redis.MasterName == "" {
		c.Cache.Redis.MasterName = "mymaster"
	}
	if c.Cache.Redis.Address == "" && c.Cache.Redis.Host != "" {
		c.Cache.Redis.Address = fmt.Sprintf("%s:%d", c.Cache.Redis.Host, c.Cache.Redis.Port)
	}

	// Memory Cache Defaults
	if c.Cache.Memory.Enabled {
		if c.Cache.Memory.DefaultTTL == 0 {
			c.Cache.Memory.DefaultTTL = 5 * time.Minute
		}
		if c.Cache.Memory.MaxEntries == 0 {
			c.Cache.Memory.MaxEntries = 10000
		}
	}

	// Crypto Defaults
	c.Crypto.PWDSecretKey = strings.TrimSpace(c.Crypto.PWDSecretKey)
	c.Crypto.PWDiv = strings.TrimSpace(c.Crypto.PWDiv)
}

func normalizeAliases(envMap map[string]string) {
	aliasGroups := [][]string{
		{"HTTP_PORT", "CARD_PORT", "CAS_PORT", "LOCAL_CARDS_PORT", "CARDLESS_WITHDRAWAL_PORT", "MASTERCARD_PORT"},
		{"NODE_ENV", "ENVIRONMENT"},
		{"LOG_LEVEL", "LOG_LEVEL"},
		{"SHUTDOWN_TIMEOUT", "SHUTDOWN_TIMEOUT", "SHUTDOWNTIMEOUT"},
		{"HTTP_BASE_PATH", "BASE_PATH"},
		{"HTTP_HOST", "HOST"},
		{"MONGODB_URL", "MONGO_URI"},
		{"MONGODB_DBNAME", "MONGO_DATABASE"},
		{"MONGODB_HOST", "MONGO_HOST"},
		{"MONGODB_PORT", "MONGO_PORT"},
		{"MONGODB_BASICAUTH", "MONGODB_BASIC_AUTH", "MONGO_BASICAUTH"},
		{"MONGODB_AUTHSOURCE", "MONGO_AUTHSOURCE"},
		{"MONGODB_OPTIONS", "MONGO_OPTIONS"},
		{"_JWTSECRET", "AUTH_JWT_SECRET", "AUTH_JWTSECRET", "JWT_SECRET"},
		{"BASIC_BASICAUTH", "BASIC_AUTH_ENCRYPTED", "BASIC_AUTH"},
		{"PG_URI", "POSTGRES_URI", "DATABASE_URL"},
		{"POSTGRES_DATABASE_HOST", "POSTGRES_HOST", "DB_HOST"},
		{"POSTGRES_DATABASE_PORT", "POSTGRES_PORT", "DB_PORT"},
		{"POSTGRES_DATABASE_USER", "POSTGRES_USER", "DB_USER"},
		{"POSTGRES_DATABASE_PASSWORD", "POSTGRES_PASSWORD", "DB_PASSWORD"},
		{"POSTGRES_DATABASE_NAME", "CAS_DB", "LOCAL_CARDS_DB", "CARDLESS_WITHDRAWAL_DB", "MASTERCARD_DB", "DATABASE_NAME", "PG_DATABASE", "DB_NAME", "POSTGRES_DB", "POSTGRES_DATABASE"},
		{"POSTGRES_SSLMODE", "DB_SSLMODE", "POSTGRES_SSL_MODE"},
		{"POSTGRES_DATABASE_BASICAUTH", "POSTGRES_BASICAUTH", "POSTGRES_BASIC_AUTH", "DB_BASICAUTH"},
		{"POSTGRES_OPTIONS", "DB_OPTIONS"},
		{"CACHE_REDIS_ADDRESS", "REDIS_ADDRESS"},
		{"REDIS_HOST", "CACHE_REDIS_HOST"},
		{"REDIS_PORT", "CACHE_REDIS_PORT"},
		{"REDIS_PASSWORD", "CACHE_REDIS_PASSWORD"},
		{"REDIS_BASICAUTH", "REDIS_INCOMING_BASICAUTH", "CACHE_REDIS_BASICAUTH"},
		{"REDIS_SENTINEL_ENABLED", "CACHE_REDIS_SENTINEL_ENABLED"},
		{"REDIS_MASTER_NAME", "CACHE_REDIS_MASTER_NAME"},
		{"REDIS_SENTINEL_ADDRS", "CACHE_REDIS_SENTINEL_ADDRS"},
		{"REDIS_DB", "CACHE_REDIS_DB"},
		{"REDIS_DIAL_TIMEOUT", "CACHE_REDIS_DIAL_TIMEOUT"},
		{"REDIS_READ_TIMEOUT", "CACHE_REDIS_READ_TIMEOUT"},
		{"REDIS_WRITE_TIMEOUT", "CACHE_REDIS_WRITE_TIMEOUT"},
		{"CACHE_MEMORY_ENABLED", "MEMORY_ENABLED"},
		{"CACHE_MEMORY_DEFAULT_TTL", "MEMORY_DEFAULT_TTL"},
		{"CACHE_MEMORY_MAX_ENTRIES", "MEMORY_MAX_ENTRIES"},
		{"PWDSecretKey", "PWD_SECRET_KEY"},
		{"PWDiv", "PWD_IV", "IV"},
		{"SHEBAMILES_BASIC_AUTH", "SHEBAMILES_BASICAUTH", "SHEBAMILES_AUTH"},
	}

	for _, group := range aliasGroups {
		canonical := group[0]
		if envMap[canonical] == "" {
			for _, alias := range group[1:] {
				if val := envMap[alias]; val != "" {
					envMap[canonical] = val
					break
				}
			}
		}
	}
}

func normalizeCardsMSAliases(envMap map[string]string) {
	normalizeAliases(envMap)
}

// ===== Vault Loader =====

type vaultBootstrapConfig struct {
	Address         string
	Path            string
	EncryptionPath  string
	Authentication  string
	Token           string
	AppRoleRoleID   string
	AppRoleSecretID string
}

func loadVaultBootstrapConfig(envMap map[string]string) (vaultBootstrapConfig, error) {
	bootstrap := vaultBootstrapConfig{
		Address:         resolveFirst(envMap, vaultAddrKey, "VAULT_URL"),
		Path:            resolveFirst(envMap, vaultPathKey, "VAULT_PATH_CARD", "VAULT_PATH_LC", "VAULT_PATH_CLW"),
		EncryptionPath:  resolveFirst(envMap, "VAULT_ENCRYPTION_PATH"),
		Authentication:  strings.ToUpper(resolveValue(envMap, vaultAuthKey)),
		Token:           resolveValue(envMap, vaultTokenKey),
		AppRoleRoleID:   resolveValue(envMap, vaultRoleIDKey),
		AppRoleSecretID: resolveValue(envMap, vaultSecretIDKey),
	}

	if bootstrap.Authentication == "" {
		switch {
		case bootstrap.Token != "":
			bootstrap.Authentication = "TOKEN"
		case bootstrap.AppRoleRoleID != "" || bootstrap.AppRoleSecretID != "":
			bootstrap.Authentication = "APPROLE"
		}
	}

	if bootstrap.Address == "" {
		return vaultBootstrapConfig{}, errors.New("vault bootstrap requires VAULT_ADDR when VAULT_PATH is set")
	}
	return bootstrap, nil
}

func loadConfigFromVault(bootstrap vaultBootstrapConfig, dotEnvValues map[string]string) (*Config, error) {
	token := bootstrap.Token
	if bootstrap.Authentication == "APPROLE" {
		t, err := loginWithAppRole(bootstrap.Address, bootstrap.AppRoleRoleID, bootstrap.AppRoleSecretID)
		if err != nil {
			return nil, fmt.Errorf("vault approle login: %w", err)
		}
		token = t
	}

	if token == "" {
		return nil, errors.New("vault token is required")
	}

	vaultData, err := readVaultSecretMap(bootstrap.Address, bootstrap.Path, token)
	if err != nil {
		return nil, fmt.Errorf("read vault main path %s: %w", bootstrap.Path, err)
	}

	vaultEnvMap := flattenVaultData(vaultData)

	encEnvMap := make(map[string]string)
	if bootstrap.EncryptionPath != "" {
		encData, err := readVaultSecretMap(bootstrap.Address, bootstrap.EncryptionPath, token)
		if err != nil {
			return nil, fmt.Errorf("read vault encryption path %s: %w", bootstrap.EncryptionPath, err)
		}
		encEnvMap = flattenVaultData(encData)
	}

	// Merge configuration maps:
	// Priority order:
	// 1. .env file
	// 2. process environment
	// 3. Vault main secrets
	// 4. Vault encryption secrets
	mergedEnv := make(map[string]string)
	for k, v := range dotEnvValues {
		mergedEnv[k] = v
	}
	for _, entry := range os.Environ() {
		parts := strings.SplitN(entry, "=", 2)
		if len(parts) == 2 && parts[1] != "" {
			mergedEnv[parts[0]] = parts[1]
		}
	}
	for k, v := range vaultEnvMap {
		mergedEnv[k] = v
	}
	for k, v := range encEnvMap {
		mergedEnv[k] = v
	}

	return buildConfigFromMap(mergedEnv, bootstrap)
}

func readVaultSecretMap(address, path, token string) (map[string]any, error) {
	if address == "" || path == "" {
		return nil, nil
	}
	cleanPath := strings.TrimLeft(strings.TrimSpace(path), "/")
	cleanPath = strings.TrimPrefix(cleanPath, "v1/")
	vaultURL := fmt.Sprintf("%s/v1/%s", strings.TrimRight(address, "/"), cleanPath)

	req, err := http.NewRequest(http.MethodGet, vaultURL, nil)
	if err != nil {
		return nil, fmt.Errorf("build vault request: %w", err)
	}
	req.Header.Set("X-Vault-Token", token)

	resp, err := vaultHTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("reach vault (%s): %w", vaultURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("vault read error: status %d, body %s", resp.StatusCode, string(body))
	}

	var envelope struct {
		Data map[string]any `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		return nil, fmt.Errorf("decode vault envelope: %w", err)
	}

	if envelope.Data == nil {
		return nil, errors.New("vault returned empty secret data")
	}

	// Handle KV v2 structure where secrets are nested in envelope.Data["data"]
	if subData, ok := envelope.Data["data"].(map[string]any); ok {
		return subData, nil
	}
	// Fall back to KV v1 where secrets are directly in envelope.Data
	return envelope.Data, nil
}

func flattenVaultData(data map[string]any) map[string]string {
	result := make(map[string]string)
	flattenVaultDataRecursive(data, "", result)
	return result
}

func flattenVaultDataRecursive(data map[string]any, prefix string, result map[string]string) {
	for k, v := range data {
		if v == nil {
			continue
		}
		if nestedMap, ok := v.(map[string]any); ok {
			newPrefix := k
			if prefix != "" {
				newPrefix = prefix + "_" + k
			}
			flattenVaultDataRecursive(nestedMap, newPrefix, result)
			continue
		}

		key := k
		if prefix != "" {
			key = prefix + "_" + k
		}

		var strVal string
		switch val := v.(type) {
		case string:
			strVal = val
		case bool:
			strVal = strconv.FormatBool(val)
		case float64:
			if val == math.Floor(val) {
				strVal = strconv.FormatInt(int64(val), 10)
			} else {
				strVal = strconv.FormatFloat(val, 'f', -1, 64)
			}
		case int:
			strVal = strconv.Itoa(val)
		case int64:
			strVal = strconv.FormatInt(val, 10)
		default:
			if b, err := json.Marshal(val); err == nil {
				strVal = string(b)
			} else {
				strVal = fmt.Sprintf("%v", val)
			}
		}

		result[key] = strVal
		upperKey := strings.ToUpper(key)
		result[upperKey] = strVal
		snakeUpper := camelToSnakeUpper(key)
		if snakeUpper != upperKey {
			result[snakeUpper] = strVal
		}
	}
}

func camelToSnakeUpper(s string) string {
	var b strings.Builder
	runes := []rune(s)
	for i, r := range runes {
		if r >= 'A' && r <= 'Z' {
			if i > 0 && runes[i-1] != '_' {
				prevIsLower := runes[i-1] >= 'a' && runes[i-1] <= 'z'
				nextIsLower := i+1 < len(runes) && runes[i+1] >= 'a' && runes[i+1] <= 'z'
				prevIsUpper := runes[i-1] >= 'A' && runes[i-1] <= 'Z'
				if prevIsLower || (prevIsUpper && nextIsLower) {
					b.WriteRune('_')
				}
			}
			b.WriteRune(r)
		} else if r == '-' || r == '.' {
			b.WriteRune('_')
		} else {
			b.WriteRune(unicode.ToUpper(r))
		}
	}
	return b.String()
}

func loginWithAppRole(addr, roleID, secretID string) (string, error) {
	loginURL := fmt.Sprintf("%s/v1/auth/approle/login", strings.TrimRight(addr, "/"))
	payload := fmt.Sprintf(`{"role_id":"%s","secret_id":"%s"}`, roleID, secretID)
	resp, err := vaultHTTPClient.Post(loginURL, "application/json", strings.NewReader(payload))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("status %d", resp.StatusCode)
	}

	var res struct {
		Auth struct {
			ClientToken string `json:"client_token"`
		} `json:"auth"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return "", err
	}
	return res.Auth.ClientToken, nil
}

// ===== Utility .env parser =====

func parseOptionalDotEnvFile(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()

	res := make(map[string]string)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "=", 2)
		if len(parts) == 2 {
			k := strings.TrimSpace(parts[0])
			v := strings.Trim(strings.TrimSpace(parts[1]), "\"'")
			res[k] = v
		}
	}
	return res, scanner.Err()
}

func resolveValue(envMap map[string]string, key string) string {
	if envMap != nil {
		if val, ok := envMap[key]; ok && val != "" {
			return val
		}
	}
	if val, ok := os.LookupEnv(key); ok && val != "" {
		return val
	}
	return ""
}

func resolveValueDefault(envMap map[string]string, key, defaultValue string) string {
	val := resolveValue(envMap, key)
	if val == "" {
		return defaultValue
	}
	return val
}

func resolveFirst(envMap map[string]string, keys ...string) string {
	for _, k := range keys {
		if val := resolveValue(envMap, k); val != "" {
			return val
		}
	}
	return ""
}

func resolveFirstDefault(envMap map[string]string, defaultValue string, keys ...string) string {
	val := resolveFirst(envMap, keys...)
	if val == "" {
		return defaultValue
	}
	return val
}

func normalizeBasePath(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || value == "/" {
		return ""
	}
	if !strings.HasPrefix(value, "/") {
		value = "/" + value
	}
	return strings.TrimRight(value, "/")
}

func splitComma(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	res := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			res = append(res, trimmed)
		}
	}
	return res
}

func parseLogLevelValue(name, value string) (slog.Level, error) {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "DEBUG":
		return slog.LevelDebug, nil
	case "INFO", "":
		return slog.LevelInfo, nil
	case "WARN":
		return slog.LevelWarn, nil
	case "ERROR":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("parse %s as log level: unsupported value %q", name, value)
	}
}

// Decode decodes a map or struct into a target destination using mapstructure tags.
// It supports weak typing, string-to-duration conversion, comma-separated slices, and custom types.
func Decode(input any, output any) error {
	decoderConfig := &mapstructure.DecoderConfig{
		Metadata:         nil,
		Result:           output,
		WeaklyTypedInput: true,
		DecodeHook: mapstructure.ComposeDecodeHookFunc(
			stringToDurationHookFunc(),
			stringToSliceHookFunc(),
			stringToNumberHookFunc(),
			stringToBoolHookFunc(),
			stringToEnvironmentHookFunc(),
			stringToLogLevelHookFunc(),
		),
	}
	decoder, err := mapstructure.NewDecoder(decoderConfig)
	if err != nil {
		return fmt.Errorf("create mapstructure decoder: %w", err)
	}
	return decoder.Decode(input)
}

func stringToDurationHookFunc() mapstructure.DecodeHookFunc {
	return func(f reflect.Type, t reflect.Type, data any) (any, error) {
		if f.Kind() != reflect.String {
			return data, nil
		}
		if t != reflect.TypeOf(time.Duration(0)) {
			return data, nil
		}
		str, ok := data.(string)
		if !ok {
			return data, nil
		}
		str = strings.TrimSpace(str)
		if str == "" {
			return time.Duration(0), nil
		}
		return time.ParseDuration(str)
	}
}

func stringToSliceHookFunc() mapstructure.DecodeHookFunc {
	return func(f reflect.Type, t reflect.Type, data any) (any, error) {
		if f.Kind() != reflect.String {
			return data, nil
		}
		if t != reflect.TypeOf([]string(nil)) {
			return data, nil
		}
		str, ok := data.(string)
		if !ok {
			return data, nil
		}
		return splitComma(str), nil
	}
}

func stringToNumberHookFunc() mapstructure.DecodeHookFunc {
	return func(f reflect.Type, t reflect.Type, data any) (any, error) {
		if f.Kind() != reflect.String {
			return data, nil
		}
		str, ok := data.(string)
		if !ok {
			return data, nil
		}
		str = strings.TrimSpace(str)
		if str == "" {
			switch t.Kind() {
			case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
				return int64(0), nil
			case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
				return uint64(0), nil
			case reflect.Float32, reflect.Float64:
				return float64(0), nil
			}
		}
		return data, nil
	}
}

func stringToBoolHookFunc() mapstructure.DecodeHookFunc {
	return func(f reflect.Type, t reflect.Type, data any) (any, error) {
		if f.Kind() != reflect.String {
			return data, nil
		}
		if t.Kind() != reflect.Bool {
			return data, nil
		}
		str, ok := data.(string)
		if !ok {
			return data, nil
		}
		str = strings.TrimSpace(str)
		if str == "" {
			return false, nil
		}
		return strconv.ParseBool(str)
	}
}

func stringToEnvironmentHookFunc() mapstructure.DecodeHookFunc {
	return func(f reflect.Type, t reflect.Type, data any) (any, error) {
		if f.Kind() != reflect.String {
			return data, nil
		}
		if t != reflect.TypeOf(Environment("")) {
			return data, nil
		}
		str, ok := data.(string)
		if !ok {
			return data, nil
		}
		str = strings.TrimSpace(str)
		if str == "" {
			return EnvironmentDevelopment, nil
		}
		return ParseEnvironment(str)
	}
}

func stringToLogLevelHookFunc() mapstructure.DecodeHookFunc {
	return func(f reflect.Type, t reflect.Type, data any) (any, error) {
		if f.Kind() != reflect.String {
			return data, nil
		}
		if t != reflect.TypeOf(slog.Level(0)) {
			return data, nil
		}
		str, ok := data.(string)
		if !ok {
			return data, nil
		}
		return parseLogLevelValue("logLevel", str)
	}
}
