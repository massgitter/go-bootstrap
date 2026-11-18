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
	"net/http"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-viper/mapstructure/v2"
	"github.com/spf13/viper"
)

var vaultHTTPClient = &http.Client{
	Timeout: 15 * time.Second,
	Transport: &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	},
}

type Config struct {
	Environment     Environment     `mapstructure:"environment"`
	LogLevel        slog.Level      `mapstructure:"logLevel"`
	ShutdownTimeout time.Duration   `mapstructure:"shutdownTimeout"`
	HTTP            HTTPConfig      `mapstructure:"http"`
	Mongo           MongoConfig     `mapstructure:"mongo"`
	Postgres        PostgresConfig  `mapstructure:"postgres"`
	Auth            AuthConfig      `mapstructure:"auth"`
	BasicAuth       BasicAuthConfig `mapstructure:"basicAuth"`
	Cache           CacheConfig     `mapstructure:"cache"`
	Crypto          CryptoConfig    `mapstructure:"crypto"`
	DashenSMSURL    string          `mapstructure:"dashenSmsUrl"`
	SMS             SMSConfig       `mapstructure:"sms"`
}

const RedactedPlaceholder = "[REDACTED]"

// MaskSecret returns RedactedPlaceholder if val is non-empty, or "" if val is empty.
func MaskSecret(val string) string {
	if val == "" {
		return ""
	}
	return RedactedPlaceholder
}

var (
	uriPasswordRegex = regexp.MustCompile(`(?i)(://[^:]+:)([^@]+)(@)`)
	dsnPasswordRegex = regexp.MustCompile(`(?i)(password=)\S+`)
)

// MaskURI replaces passwords in database URIs or DSN strings with "******".
func MaskURI(raw string) string {
	if raw == "" {
		return ""
	}
	s := uriPasswordRegex.ReplaceAllString(raw, "${1}******${3}")
	s = dsnPasswordRegex.ReplaceAllString(s, "${1}******")
	return s
}

func (c Config) Redacted() Config {
	redacted := c
	redacted.Mongo = c.Mongo.Redacted()
	redacted.Postgres = c.Postgres.Redacted()
	redacted.Auth = c.Auth.Redacted()
	redacted.BasicAuth = c.BasicAuth.Redacted()
	redacted.Cache = c.Cache.Redacted()
	redacted.Crypto = c.Crypto.Redacted()
	redacted.SMS = c.SMS.Redacted()
	redacted.DashenSMSURL = MaskURI(c.DashenSMSURL)
	return redacted
}

func (c Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("environment", c.Environment.String()),
		slog.String("logLevel", c.LogLevel.String()),
		slog.Duration("shutdownTimeout", c.ShutdownTimeout),
		slog.Any("http", c.HTTP),
		slog.Any("mongo", c.Mongo),
		slog.Any("postgres", c.Postgres),
		slog.Any("auth", c.Auth),
		slog.Any("basicAuth", c.BasicAuth),
		slog.Any("cache", c.Cache),
		slog.Any("crypto", c.Crypto),
		slog.String("DASHEN_SMS_URL", MaskURI(c.DashenSMSURL)),
		slog.Any("sms", c.SMS),
	)
}

func (c Config) String() string {
	b, err := json.Marshal(c.Redacted())
	if err != nil {
		return fmt.Sprintf("Config(env=%s, [REDACTED])", c.Environment)
	}
	return string(b)
}

func (c Config) GoString() string {
	return c.String()
}

type BasicAuthConfig struct {
	EncryptedAuth string `mapstructure:"basicAuth"`
}

func (b BasicAuthConfig) Redacted() BasicAuthConfig {
	return BasicAuthConfig{
		EncryptedAuth: MaskSecret(b.EncryptedAuth),
	}
}

func (b BasicAuthConfig) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("basicAuth", MaskSecret(b.EncryptedAuth)),
	)
}

type HTTPConfig struct {
	BasePath            string        `mapstructure:"basePath"`
	ServicePath         string        `mapstructure:"servicePath"`
	ReadTimeout         time.Duration `mapstructure:"readTimeout"`
	WriteTimeout        time.Duration `mapstructure:"writeTimeout"`
	IdleTimeout         time.Duration `mapstructure:"idleTimeout"`
	ReadHeaderTimeout   time.Duration `mapstructure:"readHeaderTimeout"`
	AllowedOrigins      []string      `mapstructure:"allowedOrigins"`
	MaxRequestBodyBytes int64         `mapstructure:"maxRequestBodyBytes"`
	RateLimitPerMinute  int           `mapstructure:"rateLimitPerMinute"`
}

// NormalizedBasePath returns the shared gateway URL path component of BasePath,
// trimmed of trailing slashes, ensuring a leading slash (e.g. "/v2.0/chatbirrapi").
// BasePath represents the shared gateway prefix common to all services and must NOT
// contain service-specific sub-paths.
// It gracefully handles full URLs like "http://localhost:8080/v2.0/chatbirrapi"
// or relative paths like "/v2.0/chatbirrapi" or "v2.0/chatbirrapi".
// If BasePath is empty, it returns "".
func (c HTTPConfig) NormalizedBasePath() string {
	raw := strings.TrimSpace(c.BasePath)
	if raw == "" {
		return ""
	}
	if idx := strings.Index(raw, "://"); idx != -1 {
		if pathIdx := strings.Index(raw[idx+3:], "/"); pathIdx != -1 {
			raw = raw[idx+3+pathIdx:]
		} else {
			raw = ""
		}
	}
	if raw == "" || raw == "/" {
		return ""
	}
	if !strings.HasPrefix(raw, "/") {
		raw = "/" + raw
	}
	return strings.TrimRight(raw, "/")
}

// NormalizedServicePath returns the service-specific sub-path (e.g. "kiosk", "mastercard", "alias-profile"),
// trimmed of leading and trailing slashes.
func (c HTTPConfig) NormalizedServicePath(override ...string) string {
	raw := c.ServicePath
	if len(override) > 0 && strings.TrimSpace(override[0]) != "" {
		raw = override[0]
	}
	raw = strings.TrimSpace(raw)
	return strings.Trim(raw, "/")
}

// RoutePrefix concatenates the shared BasePath (e.g. "/v2.0/chatbirrapi")
// with the service-specific path (e.g. "kiosk"), yielding e.g. "/v2.0/chatbirrapi/kiosk".
// BasePath contains only the shared prefix, and the service-specific path is concatenated here.
func (c HTTPConfig) RoutePrefix(serviceOverride ...string) string {
	base := c.NormalizedBasePath()
	svc := c.NormalizedServicePath(serviceOverride...)

	if base == "" && svc == "" {
		return ""
	}
	if base == "" {
		return "/" + svc
	}
	if svc == "" {
		return base
	}
	if strings.HasSuffix(base, "/"+svc) {
		return base
	}
	return base + "/" + svc
}

// Address builds the HTTP server listen address from the provided port,
// falling back to the PORT environment variable or ":8080".
func (c HTTPConfig) Address(port ...int) string {
	if len(port) > 0 && port[0] > 0 {
		return fmt.Sprintf(":%d", port[0])
	}
	if p := os.Getenv("PORT"); p != "" {
		if !strings.HasPrefix(p, ":") {
			return ":" + p
		}
		return p
	}
	return ":8080"
}

func (h HTTPConfig) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("basePath", h.BasePath),
		slog.String("servicePath", h.ServicePath),
		slog.String("routePrefix", h.RoutePrefix()),
		slog.Duration("readTimeout", h.ReadTimeout),
		slog.Duration("writeTimeout", h.WriteTimeout),
		slog.Duration("idleTimeout", h.IdleTimeout),
		slog.Duration("readHeaderTimeout", h.ReadHeaderTimeout),
		slog.Any("allowedOrigins", h.AllowedOrigins),
		slog.Int64("maxRequestBodyBytes", h.MaxRequestBodyBytes),
		slog.Int("rateLimitPerMinute", h.RateLimitPerMinute),
	)
}

type MongoConfig struct {
	URI                    string        `mapstructure:"uri"`
	Database               string        `mapstructure:"database"`
	Host                   string        `mapstructure:"host"`
	Port                   string        `mapstructure:"port"`
	EncryptedBasicAuth     string        `mapstructure:"basicAuth"`
	AuthSource             string        `mapstructure:"authSource"`
	Options                string        `mapstructure:"options"`
	ConnectTimeout         time.Duration `mapstructure:"connectTimeout"`
	Timeout                time.Duration `mapstructure:"timeout"`
	ServerSelectionTimeout time.Duration `mapstructure:"serverSelectionTimeout"`
	HeartbeatInterval      time.Duration `mapstructure:"heartbeatInterval"`
	MaxPoolSize            uint64        `mapstructure:"maxPoolSize"`
	MinPoolSize            uint64        `mapstructure:"minPoolSize"`
}

func (m MongoConfig) Redacted() MongoConfig {
	redacted := m
	redacted.URI = MaskURI(m.URI)
	redacted.EncryptedBasicAuth = MaskSecret(m.EncryptedBasicAuth)
	return redacted
}

func (m MongoConfig) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("uri", MaskURI(m.URI)),
		slog.String("database", m.Database),
		slog.String("host", m.Host),
		slog.String("port", m.Port),
		slog.String("basicAuth", MaskSecret(m.EncryptedBasicAuth)),
		slog.String("authSource", m.AuthSource),
		slog.Duration("connectTimeout", m.ConnectTimeout),
		slog.Duration("timeout", m.Timeout),
		slog.Duration("serverSelectionTimeout", m.ServerSelectionTimeout),
		slog.Duration("heartbeatInterval", m.HeartbeatInterval),
		slog.Uint64("maxPoolSize", m.MaxPoolSize),
		slog.Uint64("minPoolSize", m.MinPoolSize),
	)
}

type AuthConfig struct {
	JWTSecret          string        `mapstructure:"jwtSecret"`
	AccessTokenTTL     time.Duration `mapstructure:"accessTokenTtl"`
	RefreshTokenTTL    time.Duration `mapstructure:"refreshTokenTtl"`
	InternalSyncSecret string        `mapstructure:"internalSyncSecret"`
}

func (a AuthConfig) Redacted() AuthConfig {
	return AuthConfig{
		JWTSecret:          MaskSecret(a.JWTSecret),
		AccessTokenTTL:     a.AccessTokenTTL,
		RefreshTokenTTL:    a.RefreshTokenTTL,
		InternalSyncSecret: MaskSecret(a.InternalSyncSecret),
	}
}

func (a AuthConfig) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("jwtSecret", MaskSecret(a.JWTSecret)),
		slog.Duration("accessTokenTtl", a.AccessTokenTTL),
		slog.Duration("refreshTokenTtl", a.RefreshTokenTTL),
		slog.String("internalSyncSecret", MaskSecret(a.InternalSyncSecret)),
	)
}

type CacheConfig struct {
	Redis  RedisConfig  `mapstructure:"redis"`
	Memory MemoryConfig `mapstructure:"memory"`
}

func (c CacheConfig) Redacted() CacheConfig {
	return CacheConfig{
		Redis:  c.Redis.Redacted(),
		Memory: c.Memory,
	}
}

func (c CacheConfig) LogValue() slog.Value {
	return slog.GroupValue(
		slog.Any("redis", c.Redis),
		slog.Any("memory", c.Memory),
	)
}

type RedisConfig struct {
	Address            string        `mapstructure:"address"`
	Host               string        `mapstructure:"host"`
	Port               int           `mapstructure:"port"`
	Password           string        `mapstructure:"password"`
	EncryptedBasicAuth string        `mapstructure:"basicAuth"`
	SentinelEnabled    bool          `mapstructure:"sentinelEnabled"`
	MasterName         string        `mapstructure:"masterName"`
	SentinelAddrs      []string      `mapstructure:"sentinelAddrs"`
	DB                 int           `mapstructure:"db"`
	DialTimeout        time.Duration `mapstructure:"dialTimeout"`
	ReadTimeout        time.Duration `mapstructure:"readTimeout"`
	WriteTimeout       time.Duration `mapstructure:"writeTimeout"`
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

func (r RedisConfig) Redacted() RedisConfig {
	redacted := r
	redacted.Password = MaskSecret(r.Password)
	redacted.EncryptedBasicAuth = MaskSecret(r.EncryptedBasicAuth)
	return redacted
}

func (r RedisConfig) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("address", r.Address),
		slog.String("host", r.Host),
		slog.Int("port", r.Port),
		slog.String("password", MaskSecret(r.Password)),
		slog.String("basicAuth", MaskSecret(r.EncryptedBasicAuth)),
		slog.Bool("sentinelEnabled", r.SentinelEnabled),
		slog.String("masterName", r.MasterName),
		slog.Any("sentinelAddrs", r.SentinelAddrs),
		slog.Int("db", r.DB),
		slog.Duration("dialTimeout", r.DialTimeout),
		slog.Duration("readTimeout", r.ReadTimeout),
		slog.Duration("writeTimeout", r.WriteTimeout),
	)
}

type MemoryConfig struct {
	Enabled    bool          `mapstructure:"enabled"`
	DefaultTTL time.Duration `mapstructure:"defaultTtl"`
	MaxEntries int           `mapstructure:"maxEntries"`
}

type PostgresConfig struct {
	URI                string        `mapstructure:"uri"`
	Host               string        `mapstructure:"host"`
	Port               int           `mapstructure:"port"`
	User               string        `mapstructure:"user"`
	Password           string        `mapstructure:"password"`
	Database           string        `mapstructure:"database"`
	SSLMode            string        `mapstructure:"sslMode"`
	EncryptedBasicAuth string        `mapstructure:"basicAuth"`
	Options            string        `mapstructure:"options"`
	MaxOpenConns       int           `mapstructure:"maxOpenConns"`
	MaxIdleConns       int           `mapstructure:"maxIdleConns"`
	ConnMaxLifetime    time.Duration `mapstructure:"connMaxLifetime"`
	ConnMaxIdleTime    time.Duration `mapstructure:"connMaxIdleTime"`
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

func (p PostgresConfig) Redacted() PostgresConfig {
	redacted := p
	redacted.URI = MaskURI(p.URI)
	redacted.Password = MaskSecret(p.Password)
	redacted.EncryptedBasicAuth = MaskSecret(p.EncryptedBasicAuth)
	return redacted
}

func (p PostgresConfig) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("uri", MaskURI(p.URI)),
		slog.String("host", p.Host),
		slog.Int("port", p.Port),
		slog.String("user", p.User),
		slog.String("password", MaskSecret(p.Password)),
		slog.String("database", p.Database),
		slog.String("sslMode", p.SSLMode),
		slog.String("basicAuth", MaskSecret(p.EncryptedBasicAuth)),
		slog.String("options", p.Options),
		slog.Int("maxOpenConns", p.MaxOpenConns),
		slog.Int("maxIdleConns", p.MaxIdleConns),
		slog.Duration("connMaxLifetime", p.ConnMaxLifetime),
		slog.Duration("connMaxIdleTime", p.ConnMaxIdleTime),
	)
}

type CryptoConfig struct {
	PWDSecretKey string `mapstructure:"pwdSecretKey"`
	PWDiv        string `mapstructure:"pwdIv"`
}

func (c CryptoConfig) Redacted() CryptoConfig {
	return CryptoConfig{
		PWDSecretKey: MaskSecret(c.PWDSecretKey),
		PWDiv:        MaskSecret(c.PWDiv),
	}
}

func (c CryptoConfig) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("pwdSecretKey", MaskSecret(c.PWDSecretKey)),
		slog.String("pwdIv", MaskSecret(c.PWDiv)),
	)
}

type SMSConfig struct {
	URL          string        `mapstructure:"url"`
	DashenSMSURL string        `mapstructure:"dashenSmsUrl"`
	Timeout      time.Duration `mapstructure:"timeout"`
}

func (s SMSConfig) Redacted() SMSConfig {
	return SMSConfig{
		URL:          MaskURI(s.URL),
		DashenSMSURL: MaskURI(s.DashenSMSURL),
		Timeout:      s.Timeout,
	}
}

func (s SMSConfig) LogValue() slog.Value {
	url := s.DashenSMSURL
	if url == "" {
		url = s.URL
	}
	return slog.GroupValue(
		slog.String("dashenSmsUrl", MaskURI(url)),
		slog.Duration("timeout", s.Timeout),
	)
}

// Load builds and validates the service configuration.
// If VAULT_PATH_CARD is set, config is loaded from Vault.
// Otherwise, it loads from process environment and .env.
func Load() (*Config, error) {
	viper.Reset()
	viper.SetConfigFile(".env")
	_ = viper.ReadInConfig()
	viper.AutomaticEnv()

	VaultAddress := viper.GetString("VAULT_ADDR")
	VaultToken := viper.GetString("VAULT_TOKEN")
	VaultPath := viper.GetString("VAULT_PATH_CARD")

	if VaultPath != "" {
		if VaultAddress == "" {
			return nil, errors.New("vault address is required (VAULT_ADDR)")
		}
		if VaultToken == "" {
			return nil, errors.New("vault token is required (VAULT_TOKEN)")
		}

		vaultData, err := readVaultSecretMap(VaultAddress, VaultPath, VaultToken)
		if err != nil {
			return nil, fmt.Errorf("read vault main path %s: %w", VaultPath, err)
		}

		VaultEncryptionPath := viper.GetString("VAULT_ENCRYPTION_PATH")
		if VaultEncryptionPath != "" {
			encData, err := readVaultSecretMap(VaultAddress, VaultEncryptionPath, VaultToken)
			if err != nil {
				return nil, fmt.Errorf("read vault encryption path %s: %w", VaultEncryptionPath, err)
			}
			mergeAnyMaps(vaultData, encData)
		}

		dotEnvValues, _ := parseOptionalDotEnvFile(".env")
		mergedMap := make(map[string]any)
		for k, v := range dotEnvValues {
			mergedMap[k] = v
		}
		for _, entry := range os.Environ() {
			parts := strings.SplitN(entry, "=", 2)
			if len(parts) == 2 && parts[1] != "" {
				mergedMap[parts[0]] = parts[1]
			}
		}
		mergeAnyMaps(mergedMap, vaultData)

		return buildConfigFromMap(mergedMap)
	}

	dotEnvValues, _ := parseOptionalDotEnvFile(".env")
	envMap := make(map[string]any)
	for k, v := range dotEnvValues {
		envMap[k] = v
	}
	for _, entry := range os.Environ() {
		parts := strings.SplitN(entry, "=", 2)
		if len(parts) == 2 && parts[1] != "" {
			envMap[parts[0]] = parts[1]
		}
	}
	return buildConfigFromMap(envMap)
}

func (c Config) Validate() error {
	var problems []string

	if _, err := ParseEnvironment(c.Environment.String()); err != nil {
		problems = append(problems, err.Error())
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

func buildConfigFromMap(m any) (*Config, error) {
	var cfg Config
	if err := Decode(m, &cfg); err != nil {
		return nil, fmt.Errorf("decode config: %w", err)
	}

	applyDefaults(&cfg)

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
	c.HTTP.BasePath = strings.TrimSpace(c.HTTP.BasePath)
	if c.HTTP.BasePath == "" {
		c.HTTP.BasePath = "/v2.0/chatbirrapi"
	}
	c.HTTP.ServicePath = strings.TrimSpace(c.HTTP.ServicePath)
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

	// SMS Defaults
	c.DashenSMSURL = strings.TrimSpace(c.DashenSMSURL)
	c.SMS.URL = strings.TrimSpace(c.SMS.URL)
	c.SMS.DashenSMSURL = strings.TrimSpace(c.SMS.DashenSMSURL)
	if c.DashenSMSURL != "" {
		if c.SMS.URL == "" {
			c.SMS.URL = c.DashenSMSURL
		}
		if c.SMS.DashenSMSURL == "" {
			c.SMS.DashenSMSURL = c.DashenSMSURL
		}
	} else if c.SMS.DashenSMSURL != "" {
		c.DashenSMSURL = c.SMS.DashenSMSURL
		if c.SMS.URL == "" {
			c.SMS.URL = c.SMS.DashenSMSURL
		}
	} else if c.SMS.URL != "" {
		c.DashenSMSURL = c.SMS.URL
		c.SMS.DashenSMSURL = c.SMS.URL
	}
	if c.SMS.Timeout == 0 {
		c.SMS.Timeout = 10 * time.Second
	}
}



// ===== Vault Loader =====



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

func mergeAnyMaps(dst map[string]any, src map[string]any) {
	for k, v := range src {
		if srcMap, ok := toMapStringAny(v); ok {
			if dstMap, ok := toMapStringAny(dst[k]); ok {
				mergeAnyMaps(dstMap, srcMap)
				dst[k] = dstMap
				continue
			}
		}
		dst[k] = v
	}
}

func toMapStringAny(val any) (map[string]any, bool) {
	if val == nil {
		return nil, false
	}
	switch m := val.(type) {
	case map[string]any:
		return m, true
	case map[string]string:
		res := make(map[string]any, len(m))
		for k, v := range m {
			res[k] = v
		}
		return res, true
	default:
		v := reflect.ValueOf(val)
		if v.Kind() == reflect.Map {
			res := make(map[string]any)
			for _, key := range v.MapKeys() {
				res[fmt.Sprintf("%v", key.Interface())] = v.MapIndex(key).Interface()
			}
			return res, true
		}
		return nil, false
	}
}

func setPath(m map[string]any, parts []string, val any) {
	curr := m
	for i := 0; i < len(parts)-1; i++ {
		key := parts[i]
		next, ok := curr[key].(map[string]any)
		if !ok {
			next = make(map[string]any)
			curr[key] = next
		}
		curr = next
	}
	last := parts[len(parts)-1]
	curr[last] = val
}

func normalizeConfigInput(input any) map[string]any {
	result := make(map[string]any)
	if input == nil {
		return result
	}

	rawMap, ok := toMapStringAny(input)
	if !ok {
		return result
	}

	for k, v := range rawMap {
		// If v is a nested map, merge under section
		if nestedMap, ok := toMapStringAny(v); ok {
			sectionKey := normalizeSectionKey(k)
			if existingSection, ok := result[sectionKey].(map[string]any); ok {
				mergeAnyMaps(existingSection, nestedMap)
			} else {
				result[sectionKey] = nestedMap
			}
			continue
		}

		// If k contains a dot, e.g. "http.readTimeout"
		if strings.Contains(k, ".") {
			parts := strings.Split(k, ".")
			for i := 0; i < len(parts)-1; i++ {
				parts[i] = normalizeSectionKey(parts[i])
			}
			setPath(result, parts, v)
			continue
		}

		// Handle flat environment-style keys
		routeFlatKey(result, k, v)
	}

	return result
}

func normalizeSectionKey(key string) string {
	lower := strings.ToLower(key)
	switch lower {
	case "mongodb":
		return "mongo"
	case "basicauth", "basic_auth":
		return "basicAuth"
	default:
		return lower
	}
}

func routeFlatKey(m map[string]any, k string, v any) {
	upper := strings.ToUpper(k)
	switch upper {
	case "NODE_ENV", "ENVIRONMENT":
		m["environment"] = v
	case "LOG_LEVEL", "LOGLEVEL":
		m["logLevel"] = v
	case "SHUTDOWN_TIMEOUT", "SHUTDOWNTIMEOUT":
		m["shutdownTimeout"] = v

	// HTTP
	case "HTTP_BASE_PATH", "HTTP_BASEPATH", "BASE_PATH", "BASEPATH":
		setPath(m, []string{"http", "basePath"}, v)
	case "HTTP_SERVICE_PATH", "HTTP_SERVICEPATH", "SERVICE_PATH", "SERVICEPATH":
		setPath(m, []string{"http", "servicePath"}, v)
	case "HTTP_READ_TIMEOUT", "HTTP_READTIMEOUT":
		setPath(m, []string{"http", "readTimeout"}, v)
	case "HTTP_WRITE_TIMEOUT", "HTTP_WRITETIMEOUT":
		setPath(m, []string{"http", "writeTimeout"}, v)
	case "HTTP_IDLE_TIMEOUT", "HTTP_IDLETIMEOUT":
		setPath(m, []string{"http", "idleTimeout"}, v)
	case "HTTP_READ_HEADER_TIMEOUT", "HTTP_READHEADERTIMEOUT":
		setPath(m, []string{"http", "readHeaderTimeout"}, v)
	case "HTTP_ALLOWED_ORIGINS", "HTTP_ALLOWEDORIGINS":
		setPath(m, []string{"http", "allowedOrigins"}, v)
	case "HTTP_MAX_REQUEST_BODY_BYTES", "HTTP_MAXREQUESTBODYBYTES":
		setPath(m, []string{"http", "maxRequestBodyBytes"}, v)
	case "HTTP_RATE_LIMIT_PER_MINUTE", "HTTP_RATELIMITPERMINUTE":
		setPath(m, []string{"http", "rateLimitPerMinute"}, v)

	// Mongo
	case "MONGODB_URL", "MONGO_URI", "MONGO_URL", "MONGODB_URI":
		setPath(m, []string{"mongo", "uri"}, v)
	case "MONGODB_DBNAME", "MONGO_DATABASE", "MONGODB_DATABASE":
		setPath(m, []string{"mongo", "database"}, v)
	case "MONGODB_HOST", "MONGO_HOST":
		setPath(m, []string{"mongo", "host"}, v)
	case "MONGODB_PORT", "MONGO_PORT":
		setPath(m, []string{"mongo", "port"}, v)
	case "MONGODB_BASICAUTH", "MONGO_BASICAUTH":
		setPath(m, []string{"mongo", "basicAuth"}, v)
	case "MONGODB_AUTHSOURCE", "MONGO_AUTHSOURCE":
		setPath(m, []string{"mongo", "authSource"}, v)
	case "MONGODB_OPTIONS", "MONGO_OPTIONS":
		setPath(m, []string{"mongo", "options"}, v)
	case "MONGO_CONNECT_TIMEOUT", "MONGODB_CONNECT_TIMEOUT":
		setPath(m, []string{"mongo", "connectTimeout"}, v)
	case "MONGO_TIMEOUT", "MONGODB_TIMEOUT":
		setPath(m, []string{"mongo", "timeout"}, v)
	case "MONGO_SERVER_SELECTION_TIMEOUT", "MONGODB_SERVER_SELECTION_TIMEOUT":
		setPath(m, []string{"mongo", "serverSelectionTimeout"}, v)
	case "MONGO_HEARTBEAT_INTERVAL", "MONGODB_HEARTBEAT_INTERVAL":
		setPath(m, []string{"mongo", "heartbeatInterval"}, v)
	case "MONGO_MAX_POOL_SIZE", "MONGODB_MAX_POOL_SIZE":
		setPath(m, []string{"mongo", "maxPoolSize"}, v)
	case "MONGO_MIN_POOL_SIZE", "MONGODB_MIN_POOL_SIZE":
		setPath(m, []string{"mongo", "minPoolSize"}, v)

	// Postgres
	case "PG_URI", "POSTGRES_URI":
		setPath(m, []string{"postgres", "uri"}, v)
	case "POSTGRES_DATABASE_HOST", "POSTGRES_HOST":
		setPath(m, []string{"postgres", "host"}, v)
	case "POSTGRES_DATABASE_PORT", "POSTGRES_PORT":
		setPath(m, []string{"postgres", "port"}, v)
	case "POSTGRES_DATABASE_USER", "POSTGRES_USER":
		setPath(m, []string{"postgres", "user"}, v)
	case "POSTGRES_DATABASE_PASSWORD", "POSTGRES_PASSWORD":
		setPath(m, []string{"postgres", "password"}, v)
	case "POSTGRES_DATABASE_NAME", "POSTGRES_DATABASE":
		setPath(m, []string{"postgres", "database"}, v)
	case "POSTGRES_SSLMODE":
		setPath(m, []string{"postgres", "sslMode"}, v)
	case "POSTGRES_DATABASE_BASICAUTH", "POSTGRES_BASICAUTH":
		setPath(m, []string{"postgres", "basicAuth"}, v)
	case "POSTGRES_OPTIONS":
		setPath(m, []string{"postgres", "options"}, v)
	case "DB_MAX_OPEN_CONNS":
		setPath(m, []string{"postgres", "maxOpenConns"}, v)
	case "DB_MAX_IDLE_CONNS":
		setPath(m, []string{"postgres", "maxIdleConns"}, v)
	case "DB_CONN_MAX_LIFETIME":
		setPath(m, []string{"postgres", "connMaxLifetime"}, v)
	case "DB_CONN_MAX_IDLE_TIME":
		setPath(m, []string{"postgres", "connMaxIdleTime"}, v)

	// Auth
	case "_JWTSECRET", "JWT_SECRET", "AUTH_JWT_SECRET":
		setPath(m, []string{"auth", "jwtSecret"}, v)
	case "AUTH_ACCESS_TOKEN_TTL":
		setPath(m, []string{"auth", "accessTokenTtl"}, v)
	case "AUTH_REFRESH_TOKEN_TTL":
		setPath(m, []string{"auth", "refreshTokenTtl"}, v)
	case "AUTH_INTERNAL_SYNC_SECRET":
		setPath(m, []string{"auth", "internalSyncSecret"}, v)

	// BasicAuth
	case "BASIC_BASICAUTH":
		setPath(m, []string{"basicAuth", "basicAuth"}, v)

	// Redis
	case "CACHE_REDIS_ADDRESS", "REDIS_ADDRESS":
		setPath(m, []string{"cache", "redis", "address"}, v)
	case "REDIS_HOST":
		setPath(m, []string{"cache", "redis", "host"}, v)
	case "REDIS_PORT":
		setPath(m, []string{"cache", "redis", "port"}, v)
	case "REDIS_PASSWORD":
		setPath(m, []string{"cache", "redis", "password"}, v)
	case "REDIS_BASICAUTH":
		setPath(m, []string{"cache", "redis", "basicAuth"}, v)
	case "REDIS_SENTINEL_ENABLED":
		setPath(m, []string{"cache", "redis", "sentinelEnabled"}, v)
	case "REDIS_MASTER_NAME":
		setPath(m, []string{"cache", "redis", "masterName"}, v)
	case "REDIS_SENTINEL_ADDRS":
		setPath(m, []string{"cache", "redis", "sentinelAddrs"}, v)
	case "REDIS_DB":
		setPath(m, []string{"cache", "redis", "db"}, v)
	case "REDIS_DIAL_TIMEOUT":
		setPath(m, []string{"cache", "redis", "dialTimeout"}, v)
	case "REDIS_READ_TIMEOUT":
		setPath(m, []string{"cache", "redis", "readTimeout"}, v)
	case "REDIS_WRITE_TIMEOUT":
		setPath(m, []string{"cache", "redis", "writeTimeout"}, v)

	// Memory Cache
	case "CACHE_MEMORY_ENABLED":
		setPath(m, []string{"cache", "memory", "enabled"}, v)
	case "CACHE_MEMORY_DEFAULT_TTL":
		setPath(m, []string{"cache", "memory", "defaultTtl"}, v)
		setPath(m, []string{"cache", "memory", "defaultTTL"}, v)
	case "CACHE_MEMORY_MAX_ENTRIES":
		setPath(m, []string{"cache", "memory", "maxEntries"}, v)

	// Crypto
	case "PWDSECRETKEY", "PWD_SECRET_KEY":
		setPath(m, []string{"crypto", "pwdSecretKey"}, v)
	case "PWDIV", "PWD_IV":
		setPath(m, []string{"crypto", "pwdIv"}, v)

	// SMS & Notification Gateway
	case "DASHEN_SMS_URL", "SMS_URL", "DASHEN_SMS_BASE_URL", "DASHEN_SMSURL":
		m["dashenSmsUrl"] = v
		m["DASHEN_SMS_URL"] = v
		setPath(m, []string{"sms", "url"}, v)
		setPath(m, []string{"sms", "dashenSmsUrl"}, v)
		setPath(m, []string{"sms", "DASHEN_SMS_URL"}, v)
	case "DASHEN_SMS_TIMEOUT", "SMS_TIMEOUT":
		setPath(m, []string{"sms", "timeout"}, v)

	default:
		m[k] = v
	}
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
	normalized := normalizeConfigInput(input)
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
	return decoder.Decode(normalized)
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
