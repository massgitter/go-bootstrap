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
	ServiceName     string            `json:"serviceName"`
	Environment     Environment       `json:"environment"`
	LogLevel        slog.Level        `json:"logLevel"`
	ShutdownTimeout time.Duration     `json:"shutdownTimeout"`
	HTTP            HTTPConfig        `json:"http"`
	Mongo           MongoConfig       `json:"mongo"`
	Postgres        PostgresConfig    `json:"postgres"`
	Auth            AuthConfig        `json:"auth"`
	BasicAuth       BasicAuthConfig   `json:"basicAuth"`
	Cache           CacheConfig       `json:"cache"`
	Crypto          CryptoConfig      `json:"crypto"`
	BankClient      BankClientConfig  `json:"bankClient"`
	Vault           VaultConfig       `json:"vault"`
	Custom          map[string]string `json:"custom,omitempty"`
}

// Get returns the custom/Vault secret value for key, or empty string if not found.
func (c *Config) Get(key string) string {
	if c.Custom != nil {
		return c.Custom[key]
	}
	return ""
}

// GetDefault returns the custom/Vault secret value for key, or defaultValue if empty.
func (c *Config) GetDefault(key, defaultValue string) string {
	val := c.Get(key)
	if val == "" {
		return defaultValue
	}
	return val
}

// Bind maps all loaded configuration and Vault secrets into a target struct using mapstructure tags.
// Supports WeaklyTypedInput so string representations of numbers, booleans, and floats convert properly.
func (c *Config) Bind(target any) error {
	decoderConfig := &mapstructure.DecoderConfig{
		Metadata:         nil,
		Result:           target,
		WeaklyTypedInput: true,
		TagName:          "mapstructure",
	}
	decoder, err := mapstructure.NewDecoder(decoderConfig)
	if err != nil {
		return fmt.Errorf("create mapstructure decoder: %w", err)
	}
	return decoder.Decode(c.Custom)
}

type BasicAuthConfig struct {
	Username      string `json:"username,omitempty"`
	Password      string `json:"password,omitempty"`
	EncryptedAuth string `json:"encryptedAuth,omitempty"`
}

type HTTPConfig struct {
	BasePath            string        `json:"basePath"`
	Host                string        `json:"host"`
	Port                int           `json:"port"`
	ReadTimeout         time.Duration `json:"readTimeout"`
	WriteTimeout        time.Duration `json:"writeTimeout"`
	IdleTimeout         time.Duration `json:"idleTimeout"`
	ReadHeaderTimeout   time.Duration `json:"readHeaderTimeout"`
	AllowedOrigins      []string      `json:"allowedOrigins,omitempty"`
	MaxRequestBodyBytes int64         `json:"maxRequestBodyBytes,omitempty"`
	RateLimitPerMinute  int           `json:"rateLimitPerMinute,omitempty"`
}

func (c HTTPConfig) Address() string {
	return fmt.Sprintf("%s:%d", c.Host, c.Port)
}

type MongoConfig struct {
	URI                    string        `json:"uri"`
	Database               string        `json:"database"`
	Host                   string        `json:"host,omitempty"`
	Port                   string        `json:"port,omitempty"`
	EncryptedBasicAuth     string        `json:"encryptedBasicAuth,omitempty"`
	AuthSource             string        `json:"authSource,omitempty"`
	Options                string        `json:"options,omitempty"`
	ConnectTimeout         time.Duration `json:"connectTimeout"`
	Timeout                time.Duration `json:"timeout,omitempty"`
	ServerSelectionTimeout time.Duration `json:"serverSelectionTimeout,omitempty"`
	HeartbeatInterval      time.Duration `json:"heartbeatInterval,omitempty"`
	MaxPoolSize            uint64        `json:"maxPoolSize,omitempty"`
	MinPoolSize            uint64        `json:"minPoolSize,omitempty"`
}

type AuthConfig struct {
	JWTSecret          string        `json:"jwtSecret"`
	AccessTokenTTL     time.Duration `json:"accessTokenTtl"`
	RefreshTokenTTL    time.Duration `json:"refreshTokenTtl"`
	InternalSyncSecret string        `json:"internalSyncSecret,omitempty"`
}

type CacheConfig struct {
	Redis  RedisConfig  `json:"redis"`
	Memory MemoryConfig `json:"memory"`
}

type RedisConfig struct {
	Enabled            bool          `json:"enabled"`
	Address            string        `json:"address"`
	Host               string        `json:"host,omitempty"`
	Port               int           `json:"port,omitempty"`
	Password           string        `json:"password,omitempty"`
	EncryptedBasicAuth string        `json:"encryptedBasicAuth,omitempty"`
	SentinelEnabled    bool          `json:"sentinelEnabled,omitempty"`
	MasterName         string        `json:"masterName,omitempty"`
	SentinelAddrs      []string      `json:"sentinelAddrs,omitempty"`
	DB                 int           `json:"db"`
	DialTimeout        time.Duration `json:"dialTimeout"`
	ReadTimeout        time.Duration `json:"readTimeout"`
	WriteTimeout       time.Duration `json:"writeTimeout"`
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
	Enabled    bool          `json:"enabled"`
	DefaultTTL time.Duration `json:"defaultTTL"`
	MaxEntries int           `json:"maxEntries"`
}

type VaultConfig struct {
	Enabled              bool   `json:"enabled"`
	Address              string `json:"address,omitempty"`
	Path                 string `json:"path,omitempty"`
	EncryptionPath       string `json:"encryptionPath,omitempty"`
	AuthenticationMethod string `json:"authenticationMethod,omitempty"`
	Token                string `json:"token,omitempty"`
	AppRoleRoleID        string `json:"appRoleRoleId,omitempty"`
	AppRoleSecretID      string `json:"appRoleSecretId,omitempty"`
}

type PostgresConfig struct {
	Enabled            bool          `json:"enabled"`
	URI                string        `json:"uri,omitempty"`
	Host               string        `json:"host"`
	Port               int           `json:"port"`
	User               string        `json:"user"`
	Password           string        `json:"password,omitempty"`
	Database           string        `json:"database"`
	SSLMode            string        `json:"sslMode"`
	EncryptedBasicAuth string        `json:"encryptedBasicAuth,omitempty"`
	Options            string        `json:"options,omitempty"`
	MaxOpenConns       int           `json:"maxOpenConns"`
	MaxIdleConns       int           `json:"maxIdleConns"`
	ConnMaxLifetime    time.Duration `json:"connMaxLifetime"`
	ConnMaxIdleTime    time.Duration `json:"connMaxIdleTime"`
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
	ServerPrivateKeyHex string `json:"serverPrivateKeyHex,omitempty"`
	ServerPublicKeyHex  string `json:"serverPublicKeyHex,omitempty"`
	PWDSecretKey        string `json:"pwdSecretKey,omitempty"`
	PWDiv               string `json:"pwdIv,omitempty"`
}

type BankClientConfig struct {
	BaseURL          string        `json:"baseUrl,omitempty"`
	TokenURL         string        `json:"tokenUrl,omitempty"`
	ClientID         string        `json:"clientId,omitempty"`
	ClientSecret     string        `json:"clientSecret,omitempty"`
	APIKey           string        `json:"apiKey,omitempty"`
	CoBrandedBaseURL string        `json:"coBrandedBaseUrl,omitempty"`
	Scope            string        `json:"scope,omitempty"`
	Timeout          time.Duration `json:"timeout,omitempty"`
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
		raw, mergedEnv, err := loadRawConfigFromVault(bootstrap, dotEnvValues)
		if err != nil {
			return nil, err
		}
		return buildConfig(raw, true, bootstrap, mergedEnv)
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
	return buildConfig(raw, false, vaultBootstrapConfig{}, envMap)
}

func (c Config) Validate() error {
	var problems []string

	if strings.TrimSpace(c.ServiceName) == "" {
		problems = append(problems, "service name must not be empty")
	}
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

	if c.Cache.Redis.Enabled {
		if strings.TrimSpace(c.Cache.Redis.Address) == "" && strings.TrimSpace(c.Cache.Redis.Host) == "" && len(c.Cache.Redis.SentinelAddrs) == 0 {
			problems = append(problems, "cache.redis.address or cache.redis.host must be set when cache.redis.enabled is true")
		}
		if c.Cache.Redis.DB < 0 {
			problems = append(problems, "cache.redis.db must not be negative")
		}
		if c.Cache.Redis.DialTimeout <= 0 || c.Cache.Redis.ReadTimeout <= 0 || c.Cache.Redis.WriteTimeout <= 0 {
			problems = append(problems, "cache.redis timeouts must be greater than zero when enabled")
		}
	}
	if c.Cache.Memory.Enabled {
		if c.Cache.Memory.DefaultTTL <= 0 {
			problems = append(problems, "cache.memory.defaultTTL must be greater than zero when enabled")
		}
		if c.Cache.Memory.MaxEntries <= 0 {
			problems = append(problems, "cache.memory.maxEntries must be greater than zero when enabled")
		}
	}

	if c.Postgres.Enabled {
		if strings.TrimSpace(c.Postgres.URI) == "" {
			if strings.TrimSpace(c.Postgres.Host) == "" {
				problems = append(problems, "postgres.host must be set when postgres.enabled is true and uri is not provided")
			}
			if c.Postgres.Port <= 0 {
				problems = append(problems, "postgres.port must be positive when postgres.enabled is true and uri is not provided")
			}
			if strings.TrimSpace(c.Postgres.User) == "" {
				problems = append(problems, "postgres.user must be set when postgres.enabled is true and uri is not provided")
			}
			if strings.TrimSpace(c.Postgres.Database) == "" {
				problems = append(problems, "postgres.database must be set when postgres.enabled is true and uri is not provided")
			}
		}
	}

	if len(problems) > 0 {
		return fmt.Errorf("invalid configuration: %s", strings.Join(problems, "; "))
	}
	return nil
}

// ===== Internal Construction & Raw Types =====

type rawConfig struct {
	ServiceName     string              `json:"serviceName"`
	Environment     string              `json:"environment"`
	LogLevel        string              `json:"logLevel"`
	ShutdownTimeout string              `json:"shutdownTimeout"`
	HTTP            rawHTTPConfig       `json:"http"`
	Mongo           rawMongoConfig      `json:"mongo"`
	Postgres        rawPostgresConfig   `json:"postgres"`
	Auth            rawAuthConfig       `json:"auth"`
	BasicAuth       rawBasicAuthConfig  `json:"basicAuth"`
	Cache           rawCacheConfig      `json:"cache"`
	Crypto          rawCryptoConfig     `json:"crypto"`
	BankClient      rawBankClientConfig `json:"bankClient"`
}

type rawBasicAuthConfig struct {
	Username      string `json:"username,omitempty"`
	Password      string `json:"password,omitempty"`
	EncryptedAuth string `json:"encryptedAuth,omitempty"`
}

type rawPostgresConfig struct {
	Enabled            any    `json:"enabled"`
	URI                string `json:"uri,omitempty"`
	Host               string `json:"host"`
	Port               any    `json:"port"`
	User               string `json:"user"`
	Password           string `json:"password,omitempty"`
	Database           string `json:"database"`
	SSLMode            string `json:"sslMode"`
	EncryptedBasicAuth string `json:"encryptedBasicAuth,omitempty"`
	Options            string `json:"options,omitempty"`
	MaxOpenConns       any    `json:"maxOpenConns"`
	MaxIdleConns       any    `json:"maxIdleConns"`
	ConnMaxLifetime    string `json:"connMaxLifetime"`
	ConnMaxIdleTime    string `json:"connMaxIdleTime"`
}

type rawCryptoConfig struct {
	ServerPrivateKeyHex string `json:"serverPrivateKeyHex,omitempty"`
	ServerPublicKeyHex  string `json:"serverPublicKeyHex,omitempty"`
	PWDSecretKey        string `json:"pwdSecretKey,omitempty"`
	PWDiv               string `json:"pwdIv,omitempty"`
}

type rawBankClientConfig struct {
	BaseURL          string `json:"baseUrl,omitempty"`
	TokenURL         string `json:"tokenUrl,omitempty"`
	ClientID         string `json:"clientId,omitempty"`
	ClientSecret     string `json:"clientSecret,omitempty"`
	APIKey           string `json:"apiKey,omitempty"`
	CoBrandedBaseURL string `json:"coBrandedBaseUrl,omitempty"`
	Scope            string `json:"scope,omitempty"`
	Timeout          string `json:"timeout,omitempty"`
}

type rawHTTPConfig struct {
	BasePath            string   `json:"basePath"`
	Host                string   `json:"host"`
	Port                any      `json:"port"`
	ReadTimeout         string   `json:"readTimeout"`
	WriteTimeout        string   `json:"writeTimeout"`
	IdleTimeout         string   `json:"idleTimeout"`
	ReadHeaderTimeout   string   `json:"readHeaderTimeout"`
	AllowedOrigins      []string `json:"allowedOrigins,omitempty"`
	MaxRequestBodyBytes any      `json:"maxRequestBodyBytes,omitempty"`
	RateLimitPerMinute  any      `json:"rateLimitPerMinute,omitempty"`
}

type rawMongoConfig struct {
	URI                    string `json:"uri"`
	Database               string `json:"database"`
	Host                   string `json:"host,omitempty"`
	Port                   string `json:"port,omitempty"`
	EncryptedBasicAuth     string `json:"encryptedBasicAuth,omitempty"`
	AuthSource             string `json:"authSource,omitempty"`
	Options                string `json:"options,omitempty"`
	ConnectTimeout         string `json:"connectTimeout"`
	Timeout                string `json:"timeout,omitempty"`
	ServerSelectionTimeout string `json:"serverSelectionTimeout,omitempty"`
	HeartbeatInterval      string `json:"heartbeatInterval,omitempty"`
	MaxPoolSize            any    `json:"maxPoolSize,omitempty"`
	MinPoolSize            any    `json:"minPoolSize,omitempty"`
}

type rawAuthConfig struct {
	JWTSecret          string `json:"jwtSecret"`
	AccessTokenTTL     string `json:"accessTokenTtl"`
	RefreshTokenTTL    string `json:"refreshTokenTtl"`
	InternalSyncSecret string `json:"internalSyncSecret,omitempty"`
}

type rawCacheConfig struct {
	Redis  rawRedisConfig  `json:"redis"`
	Memory rawMemoryConfig `json:"memory"`
}

type rawRedisConfig struct {
	Enabled            any      `json:"enabled"`
	Address            string   `json:"address"`
	Host               string   `json:"host,omitempty"`
	Port               any      `json:"port,omitempty"`
	Password           string   `json:"password,omitempty"`
	EncryptedBasicAuth string   `json:"encryptedBasicAuth,omitempty"`
	SentinelEnabled    any      `json:"sentinelEnabled,omitempty"`
	MasterName         string   `json:"masterName,omitempty"`
	SentinelAddrs      []string `json:"sentinelAddrs,omitempty"`
	DB                 any      `json:"db"`
	DialTimeout        string   `json:"dialTimeout"`
	ReadTimeout        string   `json:"readTimeout"`
	WriteTimeout       string   `json:"writeTimeout"`
}

type rawMemoryConfig struct {
	Enabled    any    `json:"enabled"`
	DefaultTTL string `json:"defaultTTL"`
	MaxEntries any    `json:"maxEntries"`
}

func buildConfig(raw rawConfig, vaultEnabled bool, bootstrap vaultBootstrapConfig, customEnv map[string]string) (*Config, error) {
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

	pgEnabled, _ := toBool(raw.Postgres.Enabled, false)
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
		Enabled:            pgEnabled,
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

	bankTimeout, _ := parseOptionalDurationValue("bankClient.timeout", raw.BankClient.Timeout, 30*time.Second)
	bankClientCfg := BankClientConfig{
		BaseURL:          strings.TrimSpace(raw.BankClient.BaseURL),
		TokenURL:         strings.TrimSpace(raw.BankClient.TokenURL),
		ClientID:         strings.TrimSpace(raw.BankClient.ClientID),
		ClientSecret:     strings.TrimSpace(raw.BankClient.ClientSecret),
		APIKey:           strings.TrimSpace(raw.BankClient.APIKey),
		CoBrandedBaseURL: strings.TrimSpace(raw.BankClient.CoBrandedBaseURL),
		Scope:            strings.TrimSpace(raw.BankClient.Scope),
		Timeout:          bankTimeout,
	}

	cryptoCfg := CryptoConfig{
		ServerPrivateKeyHex: strings.TrimSpace(raw.Crypto.ServerPrivateKeyHex),
		ServerPublicKeyHex:  strings.TrimSpace(raw.Crypto.ServerPublicKeyHex),
		PWDSecretKey:        strings.TrimSpace(raw.Crypto.PWDSecretKey),
		PWDiv:               strings.TrimSpace(raw.Crypto.PWDiv),
	}

	basicAuthCfg := BasicAuthConfig{
		Username:      strings.TrimSpace(raw.BasicAuth.Username),
		Password:      strings.TrimSpace(raw.BasicAuth.Password),
		EncryptedAuth: strings.TrimSpace(raw.BasicAuth.EncryptedAuth),
	}

	cfg := &Config{
		ServiceName:     strings.TrimSpace(raw.ServiceName),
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
		BasicAuth:  basicAuthCfg,
		Cache:      cacheCfg,
		Crypto:     cryptoCfg,
		BankClient: bankClientCfg,
		Vault: VaultConfig{
			Enabled:              vaultEnabled,
			Address:              bootstrap.Address,
			Path:                 bootstrap.Path,
			EncryptionPath:       bootstrap.EncryptionPath,
			AuthenticationMethod: bootstrap.Authentication,
			Token:                bootstrap.Token,
			AppRoleRoleID:        bootstrap.AppRoleRoleID,
			AppRoleSecretID:      bootstrap.AppRoleSecretID,
		},
		Custom: customEnv,
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func buildCacheConfig(raw rawCacheConfig) (CacheConfig, error) {
	redisEnabled, _ := toBool(raw.Redis.Enabled, false)
	var redisCfg RedisConfig
	if redisEnabled {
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
			return CacheConfig{}, errors.New("cache.redis.address or cache.redis.host must be set when cache.redis.enabled is true")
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

		redisCfg = RedisConfig{
			Enabled:            true,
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
	mongoURI := resolveFirst(envMap, "MONGO_URI", "MONGODB_URL")
	if mongoURI == "" && resolveFirst(envMap, "MONGODB_HOST", "MONGO_HOST") == "" {
		mongoURI = "mongodb://localhost:27017"
	}

	pgDefault := "false"
	if resolveFirst(envMap, "PG_URI", "POSTGRES_URI", "DATABASE_URL", "POSTGRES_DATABASE_HOST", "POSTGRES_HOST", "DB_HOST", "CAS_DB", "LOCAL_CARDS_DB", "CARDLESS_WITHDRAWAL_DB", "MASTERCARD_DB") != "" {
		pgDefault = "true"
	}

	redisDefault := "false"
	if resolveFirst(envMap, "REDIS_HOST", "CACHE_REDIS_ADDRESS", "CACHE_REDIS_HOST") != "" {
		redisDefault = "true"
	}

	sentinelDefault := "false"
	if strings.Contains(resolveFirst(envMap, "REDIS_HOST"), ",") {
		sentinelDefault = "true"
	}

	return rawConfig{
		ServiceName:     resolveFirstDefault(envMap, "go-bootstrap", "SERVICE_NAME"),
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
			Database:               resolveFirstDefault(envMap, "bootstrap_db", "MONGO_DATABASE", "MONGODB_DBNAME"),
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
			Username:      resolveFirst(envMap, "BASIC_AUTH_USERNAME"),
			Password:      resolveFirst(envMap, "BASIC_AUTH_PASSWORD"),
			EncryptedAuth: resolveFirst(envMap, "BASIC_BASICAUTH", "BASIC_AUTH_ENCRYPTED"),
		},
		Postgres: rawPostgresConfig{
			Enabled:            resolveFirstDefault(envMap, pgDefault, "DB_ENABLED", "POSTGRES_ENABLED"),
			URI:                resolveFirst(envMap, "PG_URI", "POSTGRES_URI", "DATABASE_URL"),
			Host:               resolveFirstDefault(envMap, "localhost", "POSTGRES_DATABASE_HOST", "POSTGRES_HOST", "DB_HOST"),
			Port:               resolveFirstDefault(envMap, "5432", "POSTGRES_DATABASE_PORT", "POSTGRES_PORT", "DB_PORT"),
			User:               resolveFirstDefault(envMap, "postgres", "POSTGRES_DATABASE_USER", "POSTGRES_USER", "DB_USER"),
			Password:           resolveFirst(envMap, "POSTGRES_DATABASE_PASSWORD", "POSTGRES_PASSWORD", "DB_PASSWORD"),
			Database:           resolveFirstDefault(envMap, "superapp", "POSTGRES_DATABASE_NAME", "CAS_DB", "LOCAL_CARDS_DB", "CARDLESS_WITHDRAWAL_DB", "MASTERCARD_DB", "DATABASE_NAME", "PG_DATABASE", "DB_NAME", "POSTGRES_DB"),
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
				Enabled:            resolveFirstDefault(envMap, redisDefault, "REDIS_ENABLED", "CACHE_REDIS_ENABLED"),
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
			ServerPrivateKeyHex: resolveFirst(envMap, "SERVER_PRIVATE_KEY"),
			ServerPublicKeyHex:  resolveFirst(envMap, "SERVER_PUBLIC_KEY"),
			PWDSecretKey:        resolveFirst(envMap, "PWDSecretKey", "PWD_SECRET_KEY"),
			PWDiv:               resolveFirst(envMap, "PWDiv", "PWD_IV", "IV"),
		},
		BankClient: rawBankClientConfig{
			BaseURL:          resolveFirst(envMap, "BANK_BASE_URL", "CAS_BASE_URL", "MASTERCARD_BASE_URL"),
			TokenURL:         resolveFirst(envMap, "BANK_TOKEN_URL", "TOKEN_URL"),
			ClientID:         resolveFirst(envMap, "BANK_CLIENT_ID", "TOKEN_USERNAME"),
			ClientSecret:     resolveFirst(envMap, "BANK_CLIENT_SECRET", "TOKEN_PASSWORD"),
			APIKey:           resolveFirst(envMap, "BANK_API_KEY", "MASTERCARD_API_KEY"),
			CoBrandedBaseURL: resolveFirst(envMap, "BANK_CO_BRANDED_URL", "MASTERCARD_CO_BRANDED_URL"),
			Scope:            resolveFirst(envMap, "BANK_SCOPE"),
			Timeout:          resolveFirstDefault(envMap, "30s", "BANK_TIMEOUT"),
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

func loadRawConfigFromVault(bootstrap vaultBootstrapConfig, dotEnvValues map[string]string) (rawConfig, map[string]string, error) {
	token := bootstrap.Token
	if bootstrap.Authentication == "APPROLE" {
		t, err := loginWithAppRole(bootstrap.Address, bootstrap.AppRoleRoleID, bootstrap.AppRoleSecretID)
		if err != nil {
			return rawConfig{}, nil, fmt.Errorf("vault approle login: %w", err)
		}
		token = t
	}

	if token == "" {
		return rawConfig{}, nil, errors.New("vault token is required")
	}

	vaultData, err := readVaultSecretMap(bootstrap.Address, bootstrap.Path, token)
	if err != nil {
		return rawConfig{}, nil, fmt.Errorf("read vault main path %s: %w", bootstrap.Path, err)
	}

	// Check if secret data is stored as a nested rawConfig JSON
	if dataBytes, err := json.Marshal(vaultData); err == nil {
		var nested rawConfig
		if err := json.Unmarshal(dataBytes, &nested); err == nil && nested.ServiceName != "" {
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
			return nested, mergedEnv, nil
		}
	}

	// Flat production format: SCREAMING_SNAKE_CASE environment variables.
	vaultEnvMap := flattenVaultData(vaultData)

	// If encryption path is configured, read and flatten it as well.
	encEnvMap := make(map[string]string)
	if bootstrap.EncryptionPath != "" {
		encData, err := readVaultSecretMap(bootstrap.Address, bootstrap.EncryptionPath, token)
		if err != nil {
			return rawConfig{}, nil, fmt.Errorf("read vault encryption path %s: %w", bootstrap.EncryptionPath, err)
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

	return loadRawConfigFromEnv(mergedEnv), mergedEnv, nil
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
