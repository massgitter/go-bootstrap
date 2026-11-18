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
	"strconv"
	"strings"
	"time"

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
		raw, err := loadRawConfigFromVault(bootstrap, dotEnvValues)
		if err != nil {
			return nil, err
		}
		return buildConfig(raw, bootstrap)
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
	normalizeCardsMSAliases(envMap)
	raw := loadRawConfigFromEnv(envMap)
	return buildConfig(raw, vaultBootstrapConfig{})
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

// ===== Internal Construction & Raw Types =====

type rawConfig struct {
	Environment     string             `mapstructure:"NODE_ENV"`
	LogLevel        string             `mapstructure:"LOG_LEVEL"`
	ShutdownTimeout string             `mapstructure:"SHUTDOWN_TIMEOUT"`
	HTTP            rawHTTPConfig      `mapstructure:",squash"`
	Mongo           rawMongoConfig     `mapstructure:",squash"`
	Postgres        rawPostgresConfig  `mapstructure:",squash"`
	Auth            rawAuthConfig      `mapstructure:",squash"`
	BasicAuth       rawBasicAuthConfig `mapstructure:",squash"`
	Cache           rawCacheConfig     `mapstructure:",squash"`
	Crypto          rawCryptoConfig    `mapstructure:",squash"`
}

type rawBasicAuthConfig struct {
	EncryptedAuth string `mapstructure:"BASIC_BASICAUTH"`
}

type rawPostgresConfig struct {
	URI                string `mapstructure:"PG_URI"`
	Host               string `mapstructure:"POSTGRES_DATABASE_HOST"`
	Port               any    `mapstructure:"POSTGRES_DATABASE_PORT"`
	User               string `mapstructure:"POSTGRES_DATABASE_USER"`
	Password           string `mapstructure:"POSTGRES_DATABASE_PASSWORD"`
	Database           string `mapstructure:"POSTGRES_DATABASE_NAME"`
	SSLMode            string `mapstructure:"POSTGRES_SSLMODE"`
	EncryptedBasicAuth string `mapstructure:"POSTGRES_DATABASE_BASICAUTH"`
	Options            string `mapstructure:"POSTGRES_OPTIONS"`
	MaxOpenConns       any    `mapstructure:"DB_MAX_OPEN_CONNS"`
	MaxIdleConns       any    `mapstructure:"DB_MAX_IDLE_CONNS"`
	ConnMaxLifetime    string `mapstructure:"DB_CONN_MAX_LIFETIME"`
	ConnMaxIdleTime    string `mapstructure:"DB_CONN_MAX_IDLE_TIME"`
}

type rawCryptoConfig struct {
	PWDSecretKey string `mapstructure:"PWDSecretKey"`
	PWDiv        string `mapstructure:"PWDiv"`
}

type rawHTTPConfig struct {
	BasePath            string   `mapstructure:"HTTP_BASE_PATH"`
	Host                string   `mapstructure:"HTTP_HOST"`
	Port                any      `mapstructure:"HTTP_PORT"`
	ReadTimeout         string   `mapstructure:"HTTP_READ_TIMEOUT"`
	WriteTimeout        string   `mapstructure:"HTTP_WRITE_TIMEOUT"`
	IdleTimeout         string   `mapstructure:"HTTP_IDLE_TIMEOUT"`
	ReadHeaderTimeout   string   `mapstructure:"HTTP_READ_HEADER_TIMEOUT"`
	AllowedOrigins      []string `mapstructure:"HTTP_ALLOWED_ORIGINS"`
	MaxRequestBodyBytes any      `mapstructure:"HTTP_MAX_REQUEST_BODY_BYTES"`
	RateLimitPerMinute  any      `mapstructure:"HTTP_RATE_LIMIT_PER_MINUTE"`
}

type rawMongoConfig struct {
	URI                    string `mapstructure:"MONGODB_URL"`
	Database               string `mapstructure:"MONGODB_DBNAME"`
	Host                   string `mapstructure:"MONGODB_HOST"`
	Port                   string `mapstructure:"MONGODB_PORT"`
	EncryptedBasicAuth     string `mapstructure:"MONGODB_BASICAUTH"`
	AuthSource             string `mapstructure:"MONGODB_AUTHSOURCE"`
	Options                string `mapstructure:"MONGODB_OPTIONS"`
	ConnectTimeout         string `mapstructure:"MONGO_CONNECT_TIMEOUT"`
	Timeout                string `mapstructure:"MONGO_TIMEOUT"`
	ServerSelectionTimeout string `mapstructure:"MONGO_SERVER_SELECTION_TIMEOUT"`
	HeartbeatInterval      string `mapstructure:"MONGO_HEARTBEAT_INTERVAL"`
	MaxPoolSize            any    `mapstructure:"MONGO_MAX_POOL_SIZE"`
	MinPoolSize            any    `mapstructure:"MONGO_MIN_POOL_SIZE"`
}

type rawAuthConfig struct {
	JWTSecret          string `mapstructure:"_JWTSECRET"`
	AccessTokenTTL     string `mapstructure:"AUTH_ACCESS_TOKEN_TTL"`
	RefreshTokenTTL    string `mapstructure:"AUTH_REFRESH_TOKEN_TTL"`
	InternalSyncSecret string `mapstructure:"AUTH_INTERNAL_SYNC_SECRET"`
}

type rawCacheConfig struct {
	Redis  rawRedisConfig  `mapstructure:",squash"`
	Memory rawMemoryConfig `mapstructure:",squash"`
}

type rawRedisConfig struct {
	Address            string   `mapstructure:"CACHE_REDIS_ADDRESS"`
	Host               string   `mapstructure:"REDIS_HOST"`
	Port               any      `mapstructure:"REDIS_PORT"`
	Password           string   `mapstructure:"REDIS_PASSWORD"`
	EncryptedBasicAuth string   `mapstructure:"REDIS_BASICAUTH"`
	SentinelEnabled    any      `mapstructure:"REDIS_SENTINEL_ENABLED"`
	MasterName         string   `mapstructure:"REDIS_MASTER_NAME"`
	SentinelAddrs      []string `mapstructure:"REDIS_SENTINEL_ADDRS"`
	DB                 any      `mapstructure:"REDIS_DB"`
	DialTimeout        string   `mapstructure:"REDIS_DIAL_TIMEOUT"`
	ReadTimeout        string   `mapstructure:"REDIS_READ_TIMEOUT"`
	WriteTimeout       string   `mapstructure:"REDIS_WRITE_TIMEOUT"`
}

type rawMemoryConfig struct {
	Enabled    any    `mapstructure:"CACHE_MEMORY_ENABLED"`
	DefaultTTL string `mapstructure:"CACHE_MEMORY_DEFAULT_TTL"`
	MaxEntries any    `mapstructure:"CACHE_MEMORY_MAX_ENTRIES"`
}

func buildConfig(raw rawConfig, bootstrap vaultBootstrapConfig) (*Config, error) {
	environment, err := ParseEnvironment(raw.Environment)
	if err != nil {
		return nil, fmt.Errorf("parse environment: %w", err)
	}

	logLevel, err := parseLogLevelValue("logLevel", raw.LogLevel)
	if err != nil {
		return nil, err
	}

	shutdownTimeout, err := parseOptionalDurationValue("shutdownTimeout", raw.ShutdownTimeout, 15*time.Second)
	if err != nil {
		return nil, err
	}

	httpPort, err := toInt("http.port", raw.HTTP.Port)
	if err != nil {
		return nil, err
	}

	readTimeout, err := parseOptionalDurationValue("http.readTimeout", raw.HTTP.ReadTimeout, 10*time.Second)
	if err != nil {
		return nil, err
	}
	writeTimeout, err := parseOptionalDurationValue("http.writeTimeout", raw.HTTP.WriteTimeout, 10*time.Second)
	if err != nil {
		return nil, err
	}
	idleTimeout, err := parseOptionalDurationValue("http.idleTimeout", raw.HTTP.IdleTimeout, 60*time.Second)
	if err != nil {
		return nil, err
	}
	readHeaderTimeout, err := parseOptionalDurationValue("http.readHeaderTimeout", raw.HTTP.ReadHeaderTimeout, 2*time.Second)
	if err != nil {
		return nil, err
	}

	mongoConnectTimeout, _ := parseOptionalDurationValue("mongo.connectTimeout", raw.Mongo.ConnectTimeout, 10*time.Second)
	mongoTimeout, _ := parseOptionalDurationValue("mongo.timeout", raw.Mongo.Timeout, 45*time.Second)
	mongoServerSelectionTimeout, _ := parseOptionalDurationValue("mongo.serverSelectionTimeout", raw.Mongo.ServerSelectionTimeout, 5*time.Second)
	mongoHeartbeatInterval, _ := parseOptionalDurationValue("mongo.heartbeatInterval", raw.Mongo.HeartbeatInterval, 10*time.Second)
	mongoMaxPool, _ := toInt64("mongo.maxPoolSize", raw.Mongo.MaxPoolSize)
	if mongoMaxPool <= 0 {
		mongoMaxPool = 50
	}
	mongoMinPool, _ := toInt64("mongo.minPoolSize", raw.Mongo.MinPoolSize)
	if mongoMinPool <= 0 {
		mongoMinPool = 5
	}
	mongoURI := strings.TrimSpace(raw.Mongo.URI)
	if mongoURI == "" && strings.TrimSpace(raw.Mongo.Host) == "" {
		return nil, errors.New("mongo.uri or mongo.host must be set")
	}

	accessTokenTTL, err := parseOptionalDurationValue("auth.accessTokenTtl", raw.Auth.AccessTokenTTL, 15*time.Minute)
	if err != nil {
		return nil, err
	}
	refreshTokenTTL, err := parseOptionalDurationValue("auth.refreshTokenTtl", raw.Auth.RefreshTokenTTL, 7*24*time.Hour)
	if err != nil {
		return nil, err
	}
	jwtSecret, err := requireNonEmptyValue("auth.jwtSecret", raw.Auth.JWTSecret)
	if err != nil {
		return nil, err
	}

	maxRequestBodyBytes, _ := toInt64("http.maxRequestBodyBytes", raw.HTTP.MaxRequestBodyBytes)
	if maxRequestBodyBytes <= 0 {
		maxRequestBodyBytes = 2 << 20 // 2 MiB default
	}

	rateLimitPerMinute, _ := toInt("http.rateLimitPerMinute", raw.HTTP.RateLimitPerMinute)

	cacheCfg, err := buildCacheConfig(raw.Cache)
	if err != nil {
		return nil, err
	}

	pgPort, _ := toInt("postgres.port", raw.Postgres.Port)
	if pgPort == 0 {
		pgPort = 5432
	}
	pgMaxOpen, _ := toInt("postgres.maxOpenConns", raw.Postgres.MaxOpenConns)
	if pgMaxOpen <= 0 {
		pgMaxOpen = 25
	}
	pgMaxIdle, _ := toInt("postgres.maxIdleConns", raw.Postgres.MaxIdleConns)
	if pgMaxIdle <= 0 {
		pgMaxIdle = 10
	}
	pgConnMaxLifetime, _ := parseOptionalDurationValue("postgres.connMaxLifetime", raw.Postgres.ConnMaxLifetime, 15*time.Minute)
	pgConnMaxIdleTime, _ := parseOptionalDurationValue("postgres.connMaxIdleTime", raw.Postgres.ConnMaxIdleTime, 5*time.Minute)

	postgresCfg := PostgresConfig{
		URI:                strings.TrimSpace(raw.Postgres.URI),
		Host:               strings.TrimSpace(raw.Postgres.Host),
		Port:               pgPort,
		User:               strings.TrimSpace(raw.Postgres.User),
		Password:           raw.Postgres.Password,
		Database:           strings.TrimSpace(raw.Postgres.Database),
		SSLMode:            strings.TrimSpace(raw.Postgres.SSLMode),
		EncryptedBasicAuth: strings.TrimSpace(raw.Postgres.EncryptedBasicAuth),
		Options:            strings.TrimSpace(raw.Postgres.Options),
		MaxOpenConns:       pgMaxOpen,
		MaxIdleConns:       pgMaxIdle,
		ConnMaxLifetime:    pgConnMaxLifetime,
		ConnMaxIdleTime:    pgConnMaxIdleTime,
	}

	cryptoCfg := CryptoConfig{
		PWDSecretKey: strings.TrimSpace(raw.Crypto.PWDSecretKey),
		PWDiv:        strings.TrimSpace(raw.Crypto.PWDiv),
	}

	basicAuthCfg := BasicAuthConfig{
		EncryptedAuth: strings.TrimSpace(raw.BasicAuth.EncryptedAuth),
	}

	cfg := &Config{
		Environment:     environment,
		LogLevel:        logLevel,
		ShutdownTimeout: shutdownTimeout,
		HTTP: HTTPConfig{
			BasePath:            normalizeBasePath(raw.HTTP.BasePath),
			Host:                strings.TrimSpace(raw.HTTP.Host),
			Port:                httpPort,
			ReadTimeout:         readTimeout,
			WriteTimeout:        writeTimeout,
			IdleTimeout:         idleTimeout,
			ReadHeaderTimeout:   readHeaderTimeout,
			AllowedOrigins:      raw.HTTP.AllowedOrigins,
			MaxRequestBodyBytes: maxRequestBodyBytes,
			RateLimitPerMinute:  rateLimitPerMinute,
		},
		Mongo: MongoConfig{
			URI:                    mongoURI,
			Database:               strings.TrimSpace(raw.Mongo.Database),
			Host:                   strings.TrimSpace(raw.Mongo.Host),
			Port:                   strings.TrimSpace(raw.Mongo.Port),
			EncryptedBasicAuth:     strings.TrimSpace(raw.Mongo.EncryptedBasicAuth),
			AuthSource:             strings.TrimSpace(raw.Mongo.AuthSource),
			Options:                strings.TrimSpace(raw.Mongo.Options),
			ConnectTimeout:         mongoConnectTimeout,
			Timeout:                mongoTimeout,
			ServerSelectionTimeout: mongoServerSelectionTimeout,
			HeartbeatInterval:      mongoHeartbeatInterval,
			MaxPoolSize:            uint64(mongoMaxPool),
			MinPoolSize:            uint64(mongoMinPool),
		},
		Postgres: postgresCfg,
		Auth: AuthConfig{
			JWTSecret:          jwtSecret,
			AccessTokenTTL:     accessTokenTTL,
			RefreshTokenTTL:    refreshTokenTTL,
			InternalSyncSecret: raw.Auth.InternalSyncSecret,
		},
		BasicAuth: basicAuthCfg,
		Cache:     cacheCfg,
		Crypto:    cryptoCfg,
		Vault: VaultConfig{
			Address:              bootstrap.Address,
			Path:                 bootstrap.Path,
			EncryptionPath:       bootstrap.EncryptionPath,
			AuthenticationMethod: bootstrap.Authentication,
			Token:                bootstrap.Token,
			AppRoleRoleID:        bootstrap.AppRoleRoleID,
			AppRoleSecretID:      bootstrap.AppRoleSecretID,
		},
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func buildCacheConfig(raw rawCacheConfig) (CacheConfig, error) {
	addr := strings.TrimSpace(raw.Redis.Address)
	host := strings.TrimSpace(raw.Redis.Host)
	port, _ := toInt("cache.redis.port", raw.Redis.Port)
	if port == 0 {
		port = 6379
	}
	if addr == "" && host != "" {
		addr = fmt.Sprintf("%s:%d", host, port)
	}
	if addr == "" && len(raw.Redis.SentinelAddrs) == 0 {
		return CacheConfig{}, errors.New("cache.redis.address or cache.redis.host must be set")
	}
	db, _ := toInt("cache.redis.db", raw.Redis.DB)
	dialTimeout, err := parseOptionalDurationValue("cache.redis.dialTimeout", raw.Redis.DialTimeout, 5*time.Second)
	if err != nil {
		return CacheConfig{}, err
	}
	readTimeout, err := parseOptionalDurationValue("cache.redis.readTimeout", raw.Redis.ReadTimeout, 3*time.Second)
	if err != nil {
		return CacheConfig{}, err
	}
	writeTimeout, err := parseOptionalDurationValue("cache.redis.writeTimeout", raw.Redis.WriteTimeout, 3*time.Second)
	if err != nil {
		return CacheConfig{}, err
	}
	sentinelEnabled, _ := toBool(raw.Redis.SentinelEnabled, false)
	masterName := strings.TrimSpace(raw.Redis.MasterName)
	if sentinelEnabled && masterName == "" {
		masterName = "mymaster"
	}

	redisCfg := RedisConfig{
		Address:            addr,
		Host:               host,
		Port:               port,
		Password:           raw.Redis.Password,
		EncryptedBasicAuth: strings.TrimSpace(raw.Redis.EncryptedBasicAuth),
		SentinelEnabled:    sentinelEnabled,
		MasterName:         masterName,
		SentinelAddrs:      raw.Redis.SentinelAddrs,
		DB:                 db,
		DialTimeout:        dialTimeout,
		ReadTimeout:        readTimeout,
		WriteTimeout:       writeTimeout,
	}

	memoryEnabled, _ := toBool(raw.Memory.Enabled, false)
	var memoryCfg MemoryConfig
	if memoryEnabled {
		ttl, err := parseOptionalDurationValue("cache.memory.defaultTTL", raw.Memory.DefaultTTL, 5*time.Minute)
		if err != nil {
			return CacheConfig{}, err
		}
		maxEntries, _ := toInt("cache.memory.maxEntries", raw.Memory.MaxEntries)
		if maxEntries <= 0 {
			maxEntries = 10000
		}
		memoryCfg = MemoryConfig{
			Enabled:    true,
			DefaultTTL: ttl,
			MaxEntries: maxEntries,
		}
	}

	return CacheConfig{Redis: redisCfg, Memory: memoryCfg}, nil
}

// ===== Helpers for parsing & defaults =====

func parseDurationValue(name, value string) (time.Duration, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, fmt.Errorf("%s must be set", name)
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("parse %s as duration: %w", name, err)
	}
	return parsed, nil
}

func parseOptionalDurationValue(name, value string, defaultValue time.Duration) (time.Duration, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return defaultValue, nil
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("parse %s as duration: %w", name, err)
	}
	return parsed, nil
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

func requireNonEmptyValue(name, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", fmt.Errorf("%s must be set", name)
	}
	return value, nil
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

func toInt(name string, v any) (int, error) {
	if v == nil {
		return 0, nil
	}
	switch val := v.(type) {
	case int:
		return val, nil
	case float64:
		return int(val), nil
	case string:
		if strings.TrimSpace(val) == "" {
			return 0, nil
		}
		return strconv.Atoi(strings.TrimSpace(val))
	default:
		return 0, fmt.Errorf("%s invalid int format", name)
	}
}

func toInt64(name string, v any) (int64, error) {
	if v == nil {
		return 0, nil
	}
	switch val := v.(type) {
	case int64:
		return val, nil
	case int:
		return int64(val), nil
	case float64:
		return int64(val), nil
	case string:
		if strings.TrimSpace(val) == "" {
			return 0, nil
		}
		return strconv.ParseInt(strings.TrimSpace(val), 10, 64)
	default:
		return 0, fmt.Errorf("%s invalid int64 format", name)
	}
}

func toBool(v any, defaultValue bool) (bool, error) {
	if v == nil {
		return defaultValue, nil
	}
	switch val := v.(type) {
	case bool:
		return val, nil
	case string:
		if strings.TrimSpace(val) == "" {
			return defaultValue, nil
		}
		return strconv.ParseBool(strings.TrimSpace(val))
	default:
		return false, fmt.Errorf("invalid bool format")
	}
}

// ===== Direct Env Loader =====

func loadRawConfigFromEnv(envMap map[string]string) rawConfig {
	mongoURI := resolveFirst(envMap, "MONGODB_URL", "MONGO_URI")

	sentinelDefault := "false"
	if strings.Contains(resolveFirst(envMap, "REDIS_HOST"), ",") {
		sentinelDefault = "true"
	}

	return rawConfig{
		Environment:     resolveFirstDefault(envMap, "development", "ENVIRONMENT", "NODE_ENV"),
		LogLevel:        resolveFirstDefault(envMap, "INFO", "LOG_LEVEL"),
		ShutdownTimeout: resolveFirstDefault(envMap, "15s", "SHUTDOWN_TIMEOUT"),
		HTTP: rawHTTPConfig{
			BasePath:            resolveFirst(envMap, "HTTP_BASE_PATH"),
			Host:                resolveFirstDefault(envMap, "0.0.0.0", "HTTP_HOST"),
			Port:                resolveFirstDefault(envMap, "8080", "HTTP_PORT", "CARD_PORT", "CAS_PORT", "LOCAL_CARDS_PORT", "CARDLESS_WITHDRAWAL_PORT", "MASTERCARD_PORT"),
			ReadTimeout:         resolveFirstDefault(envMap, "10s", "HTTP_READ_TIMEOUT"),
			WriteTimeout:        resolveFirstDefault(envMap, "10s", "HTTP_WRITE_TIMEOUT"),
			IdleTimeout:         resolveFirstDefault(envMap, "60s", "HTTP_IDLE_TIMEOUT"),
			ReadHeaderTimeout:   resolveFirstDefault(envMap, "5s", "HTTP_READ_HEADER_TIMEOUT"),
			AllowedOrigins:      splitComma(resolveFirst(envMap, "HTTP_ALLOWED_ORIGINS")),
			MaxRequestBodyBytes: resolveFirstDefault(envMap, "2097152", "HTTP_MAX_REQUEST_BODY_BYTES"),
			RateLimitPerMinute:  resolveFirstDefault(envMap, "600", "HTTP_RATE_LIMIT_PER_MINUTE"),
		},
		Mongo: rawMongoConfig{
			URI:                    mongoURI,
			Database:               resolveFirst(envMap, "MONGODB_DBNAME", "MONGO_DATABASE"),
			Host:                   resolveFirst(envMap, "MONGODB_HOST", "MONGO_HOST"),
			Port:                   resolveFirst(envMap, "MONGODB_PORT", "MONGO_PORT"),
			EncryptedBasicAuth:     resolveFirst(envMap, "MONGODB_BASICAUTH", "MONGODB_BASIC_AUTH", "MONGO_BASICAUTH"),
			AuthSource:             resolveFirst(envMap, "MONGODB_AUTHSOURCE", "MONGO_AUTHSOURCE"),
			Options:                resolveFirst(envMap, "MONGODB_OPTIONS", "MONGO_OPTIONS"),
			ConnectTimeout:         resolveFirstDefault(envMap, "10s", "MONGO_CONNECT_TIMEOUT"),
			Timeout:                resolveFirstDefault(envMap, "45s", "MONGO_TIMEOUT"),
			ServerSelectionTimeout: resolveFirstDefault(envMap, "5s", "MONGO_SERVER_SELECTION_TIMEOUT"),
			HeartbeatInterval:      resolveFirstDefault(envMap, "10s", "MONGO_HEARTBEAT_INTERVAL"),
			MaxPoolSize:            resolveFirstDefault(envMap, "50", "MONGO_MAX_POOL_SIZE"),
			MinPoolSize:            resolveFirstDefault(envMap, "5", "MONGO_MIN_POOL_SIZE"),
		},
		Auth: rawAuthConfig{
			JWTSecret:          resolveFirst(envMap, "AUTH_JWT_SECRET", "_JWTSECRET"),
			AccessTokenTTL:     resolveFirstDefault(envMap, "1h", "AUTH_ACCESS_TOKEN_TTL"),
			RefreshTokenTTL:    resolveFirstDefault(envMap, "168h", "AUTH_REFRESH_TOKEN_TTL"),
			InternalSyncSecret: resolveFirst(envMap, "AUTH_INTERNAL_SYNC_SECRET"),
		},
		BasicAuth: rawBasicAuthConfig{
			EncryptedAuth: resolveFirst(envMap, "BASIC_BASICAUTH", "BASIC_AUTH_ENCRYPTED"),
		},
		Postgres: rawPostgresConfig{
			URI:                resolveFirst(envMap, "PG_URI", "POSTGRES_URI", "DATABASE_URL"),
			Host:               resolveFirst(envMap, "POSTGRES_DATABASE_HOST", "POSTGRES_HOST", "DB_HOST"),
			Port:               resolveFirst(envMap, "POSTGRES_DATABASE_PORT", "POSTGRES_PORT", "DB_PORT"),
			User:               resolveFirst(envMap, "POSTGRES_DATABASE_USER", "POSTGRES_USER", "DB_USER"),
			Password:           resolveFirst(envMap, "POSTGRES_DATABASE_PASSWORD", "POSTGRES_PASSWORD", "DB_PASSWORD"),
			Database:           resolveFirst(envMap, "POSTGRES_DATABASE_NAME", "CAS_DB", "LOCAL_CARDS_DB", "CARDLESS_WITHDRAWAL_DB", "MASTERCARD_DB", "DATABASE_NAME", "PG_DATABASE", "DB_NAME", "POSTGRES_DB"),
			SSLMode:            resolveFirstDefault(envMap, "disable", "POSTGRES_SSLMODE", "DB_SSLMODE"),
			EncryptedBasicAuth: resolveFirst(envMap, "POSTGRES_DATABASE_BASICAUTH", "POSTGRES_BASICAUTH", "POSTGRES_BASIC_AUTH", "DB_BASICAUTH"),
			Options:            resolveFirst(envMap, "POSTGRES_OPTIONS", "DB_OPTIONS"),
			MaxOpenConns:       resolveFirstDefault(envMap, "25", "DB_MAX_OPEN_CONNS"),
			MaxIdleConns:       resolveFirstDefault(envMap, "10", "DB_MAX_IDLE_CONNS"),
			ConnMaxLifetime:    resolveFirstDefault(envMap, "15m", "DB_CONN_MAX_LIFETIME"),
			ConnMaxIdleTime:    resolveFirstDefault(envMap, "5m", "DB_CONN_MAX_IDLE_TIME"),
		},
		Cache: rawCacheConfig{
			Redis: rawRedisConfig{
				Address:            resolveFirst(envMap, "CACHE_REDIS_ADDRESS", "REDIS_ADDRESS"),
				Host:               resolveFirst(envMap, "REDIS_HOST", "CACHE_REDIS_HOST"),
				Port:               resolveFirstDefault(envMap, "6379", "REDIS_PORT", "CACHE_REDIS_PORT"),
				Password:           resolveFirst(envMap, "REDIS_PASSWORD", "CACHE_REDIS_PASSWORD"),
				EncryptedBasicAuth: resolveFirst(envMap, "REDIS_BASICAUTH", "REDIS_INCOMING_BASICAUTH", "CACHE_REDIS_BASICAUTH"),
				SentinelEnabled:    resolveFirstDefault(envMap, sentinelDefault, "REDIS_SENTINEL_ENABLED", "CACHE_REDIS_SENTINEL_ENABLED"),
				MasterName:         resolveFirstDefault(envMap, "mymaster", "REDIS_MASTER_NAME", "CACHE_REDIS_MASTER_NAME"),
				SentinelAddrs:      splitComma(resolveFirst(envMap, "REDIS_SENTINEL_ADDRS", "CACHE_REDIS_SENTINEL_ADDRS")),
				DB:                 resolveFirstDefault(envMap, "0", "REDIS_DB", "CACHE_REDIS_DB"),
				DialTimeout:        resolveFirstDefault(envMap, "5s", "REDIS_DIAL_TIMEOUT", "CACHE_REDIS_DIAL_TIMEOUT"),
				ReadTimeout:        resolveFirstDefault(envMap, "3s", "REDIS_READ_TIMEOUT", "CACHE_REDIS_READ_TIMEOUT"),
				WriteTimeout:       resolveFirstDefault(envMap, "3s", "REDIS_WRITE_TIMEOUT", "CACHE_REDIS_WRITE_TIMEOUT"),
			},
			Memory: rawMemoryConfig{
				Enabled:    resolveFirstDefault(envMap, "true", "CACHE_MEMORY_ENABLED"),
				DefaultTTL: resolveFirstDefault(envMap, "5m", "CACHE_MEMORY_DEFAULT_TTL"),
				MaxEntries: resolveFirstDefault(envMap, "5000", "CACHE_MEMORY_MAX_ENTRIES"),
			},
		},
		Crypto: rawCryptoConfig{
			PWDSecretKey: resolveFirst(envMap, "PWDSecretKey", "PWD_SECRET_KEY"),
			PWDiv:        resolveFirst(envMap, "PWDiv", "PWD_IV", "IV"),
		},
	}
}

func normalizeCardsMSAliases(envMap map[string]string) {
	if envMap["SHEBAMILES_BASIC_AUTH"] == "" {
		if val := envMap["SHEBAMILES_BASICAUTH"]; val != "" {
			envMap["SHEBAMILES_BASIC_AUTH"] = val
		} else if val := envMap["SHEBAMILES_AUTH"]; val != "" {
			envMap["SHEBAMILES_BASIC_AUTH"] = val
		}
	}
	if envMap["POSTGRES_DATABASE_BASICAUTH"] == "" {
		if val := envMap["POSTGRES_BASICAUTH"]; val != "" {
			envMap["POSTGRES_DATABASE_BASICAUTH"] = val
		} else if val := envMap["POSTGRES_BASIC_AUTH"]; val != "" {
			envMap["POSTGRES_DATABASE_BASICAUTH"] = val
		}
	}
	if envMap["POSTGRES_DATABASE_HOST"] == "" {
		if val := envMap["POSTGRES_HOST"]; val != "" {
			envMap["POSTGRES_DATABASE_HOST"] = val
		}
	}
	if envMap["POSTGRES_DATABASE_PORT"] == "" {
		if val := envMap["POSTGRES_PORT"]; val != "" {
			envMap["POSTGRES_DATABASE_PORT"] = val
		}
	}
	if envMap["MASTERCARD_DB"] == "" {
		if val := envMap["POSTGRES_DATABASE_NAME"]; val != "" {
			envMap["MASTERCARD_DB"] = val
		} else if val := envMap["DATABASE_NAME"]; val != "" {
			envMap["MASTERCARD_DB"] = val
		} else if val := envMap["POSTGRES_DB"]; val != "" {
			envMap["MASTERCARD_DB"] = val
		} else if val := envMap["PG_DATABASE"]; val != "" {
			envMap["MASTERCARD_DB"] = val
		}
	}
	if envMap["MONGODB_BASICAUTH"] == "" {
		if val := envMap["MONGODB_BASIC_AUTH"]; val != "" {
			envMap["MONGODB_BASICAUTH"] = val
		} else if val := envMap["MONGO_BASICAUTH"]; val != "" {
			envMap["MONGODB_BASICAUTH"] = val
		}
	}
	if envMap["MONGODB_HOST"] == "" {
		if val := envMap["MONGO_HOST"]; val != "" {
			envMap["MONGODB_HOST"] = val
		}
	}
	if envMap["MONGODB_PORT"] == "" {
		if val := envMap["MONGO_PORT"]; val != "" {
			envMap["MONGODB_PORT"] = val
		}
	}
	if envMap["MONGODB_AUTHSOURCE"] == "" {
		if val := envMap["MONGO_AUTHSOURCE"]; val != "" {
			envMap["MONGODB_AUTHSOURCE"] = val
		}
	}
	if envMap["MONGODB_OPTIONS"] == "" {
		if val := envMap["MONGO_OPTIONS"]; val != "" {
			envMap["MONGODB_OPTIONS"] = val
		}
	}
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

func loadRawConfigFromVault(bootstrap vaultBootstrapConfig, dotEnvValues map[string]string) (rawConfig, error) {
	token := bootstrap.Token
	if bootstrap.Authentication == "APPROLE" {
		t, err := loginWithAppRole(bootstrap.Address, bootstrap.AppRoleRoleID, bootstrap.AppRoleSecretID)
		if err != nil {
			return rawConfig{}, fmt.Errorf("vault approle login: %w", err)
		}
		token = t
	}

	if token == "" {
		return rawConfig{}, errors.New("vault token is required")
	}

	vaultData, err := readVaultSecretMap(bootstrap.Address, bootstrap.Path, token)
	if err != nil {
		return rawConfig{}, fmt.Errorf("read vault main path %s: %w", bootstrap.Path, err)
	}

	// Check if secret data is stored as a nested rawConfig JSON (e.g., {"http": {...}, "mongo": {...}})
	if isNestedRawConfig(vaultData) {
		if dataBytes, err := json.Marshal(vaultData); err == nil {
			var nested rawConfig
			if err := json.Unmarshal(dataBytes, &nested); err == nil {
				return nested, nil
			}
		}
	}

	// Flat production format: SCREAMING_SNAKE_CASE environment variables.
	vaultEnvMap := flattenVaultData(vaultData)

	// If encryption path is configured, read and flatten it as well.
	encEnvMap := make(map[string]string)
	if bootstrap.EncryptionPath != "" {
		encData, err := readVaultSecretMap(bootstrap.Address, bootstrap.EncryptionPath, token)
		if err != nil {
			return rawConfig{}, fmt.Errorf("read vault encryption path %s: %w", bootstrap.EncryptionPath, err)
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

	normalizeCardsMSAliases(mergedEnv)

	return loadRawConfigFromEnv(mergedEnv), nil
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
	result := make(map[string]string, len(data))
	for k, v := range data {
		if v == nil {
			result[k] = ""
			continue
		}
		switch val := v.(type) {
		case string:
			result[k] = val
		case bool:
			result[k] = strconv.FormatBool(val)
		case float64:
			if val == math.Floor(val) {
				result[k] = strconv.FormatInt(int64(val), 10)
			} else {
				result[k] = strconv.FormatFloat(val, 'f', -1, 64)
			}
		case int:
			result[k] = strconv.Itoa(val)
		case int64:
			result[k] = strconv.FormatInt(val, 10)
		default:
			if b, err := json.Marshal(val); err == nil {
				result[k] = string(b)
			} else {
				result[k] = fmt.Sprintf("%v", val)
			}
		}
	}
	return result
}

func isNestedRawConfig(vaultData map[string]any) bool {
	if _, ok := vaultData["http"].(map[string]any); ok {
		return true
	}
	if _, ok := vaultData["mongo"].(map[string]any); ok {
		return true
	}
	if _, ok := vaultData["postgres"].(map[string]any); ok {
		return true
	}
	return false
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

// Decode decodes a map or struct into a target destination using mapstructure tags.
// It supports weak typing, string-to-duration conversion, and comma-separated slices.
func Decode(input any, output any) error {
	decoderConfig := &mapstructure.DecoderConfig{
		Metadata:         nil,
		Result:           output,
		WeaklyTypedInput: true,
		DecodeHook: mapstructure.ComposeDecodeHookFunc(
			mapstructure.StringToTimeDurationHookFunc(),
			mapstructure.StringToSliceHookFunc(","),
		),
	}
	decoder, err := mapstructure.NewDecoder(decoderConfig)
	if err != nil {
		return fmt.Errorf("create mapstructure decoder: %w", err)
	}
	return decoder.Decode(input)
}
