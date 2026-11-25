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
	SMS             SMSConfig         `mapstructure:"sms"`
	PushToken       PushTokenConfig   `mapstructure:"pushToken"`
	Bank            BankConfig        `mapstructure:"bank"`
	Collections     CollectionsConfig `mapstructure:"collections"`
	App             AppConfig         `mapstructure:"app"`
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
	redacted.PushToken = c.PushToken.Redacted()
	redacted.Bank = c.Bank.Redacted()
	redacted.Collections = c.Collections.Redacted()
	redacted.App = c.App.Redacted()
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
		slog.Any("sms", c.SMS),
		slog.Any("pushToken", c.PushToken),
		slog.Any("bank", c.Bank),
		slog.Any("collections", c.Collections),
		slog.Any("app", c.App),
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
	redacted.EncryptedBasicAuth = MaskSecret(m.EncryptedBasicAuth)
	return redacted
}

func (m MongoConfig) LogValue() slog.Value {
	return slog.GroupValue(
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
	SessionThreshold   string        `mapstructure:"sessionThreshold"`
	TempSessionTimeout string        `mapstructure:"tempSessionTimeout"`
	ApproveSecret      string        `mapstructure:"approveSecret"`
}

func (a AuthConfig) Redacted() AuthConfig {
	return AuthConfig{
		JWTSecret:          MaskSecret(a.JWTSecret),
		AccessTokenTTL:     a.AccessTokenTTL,
		RefreshTokenTTL:    a.RefreshTokenTTL,
		InternalSyncSecret: MaskSecret(a.InternalSyncSecret),
		SessionThreshold:   a.SessionThreshold,
		TempSessionTimeout: a.TempSessionTimeout,
		ApproveSecret:      MaskSecret(a.ApproveSecret),
	}
}

func (a AuthConfig) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("jwtSecret", MaskSecret(a.JWTSecret)),
		slog.Duration("accessTokenTtl", a.AccessTokenTTL),
		slog.Duration("refreshTokenTtl", a.RefreshTokenTTL),
		slog.String("internalSyncSecret", MaskSecret(a.InternalSyncSecret)),
		slog.String("sessionThreshold", a.SessionThreshold),
		slog.String("tempSessionTimeout", a.TempSessionTimeout),
		slog.String("approveSecret", MaskSecret(a.ApproveSecret)),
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
	Host               string        `mapstructure:"host"`
	Port               int           `mapstructure:"port"`
	SSLMode            string        `mapstructure:"sslMode"`
	EncryptedBasicAuth string        `mapstructure:"basicAuth"`
	Options            string        `mapstructure:"options"`
	MaxOpenConns       int           `mapstructure:"maxOpenConns"`
	MaxIdleConns       int           `mapstructure:"maxIdleConns"`
	ConnMaxLifetime    time.Duration `mapstructure:"connMaxLifetime"`
	ConnMaxIdleTime    time.Duration `mapstructure:"connMaxIdleTime"`
}

func (p PostgresConfig) DSN(databaseName ...string) string {
	ssl := p.SSLMode
	if ssl == "" {
		ssl = "disable"
	}
	dbName := ""
	if len(databaseName) > 0 {
		dbName = strings.TrimSpace(databaseName[0])
	}
	var dsn string
	if dbName != "" {
		dsn = fmt.Sprintf("host=%s port=%d dbname=%s sslmode=%s",
			p.Host, p.Port, dbName, ssl)
	} else {
		dsn = fmt.Sprintf("host=%s port=%d sslmode=%s",
			p.Host, p.Port, ssl)
	}
	if p.Options != "" {
		dsn += " " + p.Options
	}
	return dsn
}

func (p PostgresConfig) Redacted() PostgresConfig {
	redacted := p
	redacted.EncryptedBasicAuth = MaskSecret(p.EncryptedBasicAuth)
	return redacted
}

func (p PostgresConfig) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("host", p.Host),
		slog.Int("port", p.Port),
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
	PWDSecretKey     string `mapstructure:"pwdSecretKey"`
	PWDiv            string `mapstructure:"pwdIv"`
	ServerPrivateKey string `mapstructure:"serverPrivateKey"`
	ServerPublicKey  string `mapstructure:"serverPublicKey"`
}

func (c CryptoConfig) Redacted() CryptoConfig {
	return CryptoConfig{
		PWDSecretKey:     MaskSecret(c.PWDSecretKey),
		PWDiv:            MaskSecret(c.PWDiv),
		ServerPrivateKey: MaskSecret(c.ServerPrivateKey),
		ServerPublicKey:  c.ServerPublicKey,
	}
}

func (c CryptoConfig) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("pwdSecretKey", MaskSecret(c.PWDSecretKey)),
		slog.String("pwdIv", MaskSecret(c.PWDiv)),
		slog.String("serverPrivateKey", MaskSecret(c.ServerPrivateKey)),
		slog.String("serverPublicKey", c.ServerPublicKey),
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

// PushTokenConfig holds Google Service Account credentials used for FCM (Firebase Cloud Messaging)
// and mobile push notification delivery across all services.
type PushTokenConfig struct {
	PushTokenType                string `mapstructure:"pushTokenType"`
	PushTokenPrivateKey          string `mapstructure:"pushTokenPrivateKey"`
	PushTokenProjectId           string `mapstructure:"pushTokenProjectId"`
	PushTokenPrivateKeyId        string `mapstructure:"pushTokenPrivateKeyId"`
	PushTokenClientEmail         string `mapstructure:"pushTokenClientEmail"`
	PushTokenClientId            string `mapstructure:"pushTokenClientId"`
	PushTokenAuthURI             string `mapstructure:"pushTokenAuthUri"`
	PushTokenTokenURI            string `mapstructure:"pushTokenTokenUri"`
	PushTokenAuthProviderCertURL string `mapstructure:"pushTokenAuthProviderCertUrl"`
	PushTokenClientCertURL       string `mapstructure:"pushTokenClientCertUrl"`
	PushTokenUniverseDomain      string `mapstructure:"pushTokenUniverseDomain"`
}

func (p PushTokenConfig) Redacted() PushTokenConfig {
	redacted := p
	redacted.PushTokenPrivateKey = MaskSecret(p.PushTokenPrivateKey)
	return redacted
}

func (p PushTokenConfig) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("pushTokenType", p.PushTokenType),
		slog.String("pushTokenProjectId", p.PushTokenProjectId),
		slog.String("pushTokenClientEmail", p.PushTokenClientEmail),
		slog.String("pushTokenClientId", p.PushTokenClientId),
		slog.String("pushTokenPrivateKey", MaskSecret(p.PushTokenPrivateKey)),
	)
}

// FormattedPrivateKey returns PushTokenPrivateKey with escaped newlines (`\n`) replaced by actual newlines.
func (p PushTokenConfig) FormattedPrivateKey() string {
	return strings.ReplaceAll(p.PushTokenPrivateKey, "\\n", "\n")
}

// ServiceAccountJSON returns the Google service account JSON representation of the push token credentials.
func (p PushTokenConfig) ServiceAccountJSON() ([]byte, error) {
	if p.PushTokenClientEmail == "" || p.PushTokenPrivateKey == "" {
		return nil, errors.New("push token credentials not configured")
	}
	sa := map[string]string{
		"type":                        p.PushTokenType,
		"project_id":                  p.PushTokenProjectId,
		"private_key_id":              p.PushTokenPrivateKeyId,
		"private_key":                 p.FormattedPrivateKey(),
		"client_email":                p.PushTokenClientEmail,
		"client_id":                   p.PushTokenClientId,
		"auth_uri":                    p.PushTokenAuthURI,
		"token_uri":                   p.PushTokenTokenURI,
		"auth_provider_x509_cert_url": p.PushTokenAuthProviderCertURL,
		"client_x509_cert_url":        p.PushTokenClientCertURL,
		"universe_domain":             p.PushTokenUniverseDomain,
	}
	return json.Marshal(sa)
}

// IsConfigured returns true if both PushTokenClientEmail and PushTokenPrivateKey are present.
func (p PushTokenConfig) IsConfigured() bool {
	return strings.TrimSpace(p.PushTokenClientEmail) != "" && strings.TrimSpace(p.PushTokenPrivateKey) != ""
}

// BankConfig holds credentials and endpoints for integration with the core Dashen Bank APIs.
type BankConfig struct {
	BaseURL       string `mapstructure:"baseUrl"`
	TokenURL      string `mapstructure:"tokenUrl"`
	ClientID      string `mapstructure:"clientId"`
	ClientSecret  string `mapstructure:"clientSecret"`
	InstitutionID string `mapstructure:"institutionId"`
	Scope         string `mapstructure:"scope"`
}

func (b BankConfig) Redacted() BankConfig {
	redacted := b
	redacted.ClientSecret = MaskSecret(b.ClientSecret)
	return redacted
}

func (b BankConfig) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("baseUrl", MaskURI(b.BaseURL)),
		slog.String("tokenUrl", MaskURI(b.TokenURL)),
		slog.String("clientId", b.ClientID),
		slog.String("clientSecret", MaskSecret(b.ClientSecret)),
		slog.String("institutionId", b.InstitutionID),
		slog.String("scope", b.Scope),
	)
}

// CollectionsConfig holds canonical MongoDB collection names shared across services.
type CollectionsConfig struct {
	Users          string `mapstructure:"users"`
	LinkedAccounts string `mapstructure:"linkedAccounts"`
	Notifications  string `mapstructure:"notifications"`
}

func (c CollectionsConfig) Redacted() CollectionsConfig {
	return c
}

func (c CollectionsConfig) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("users", c.Users),
		slog.String("linkedAccounts", c.LinkedAccounts),
		slog.String("notifications", c.Notifications),
	)
}

// AppConfig defines service-specific settings such as listen port, service route segment,
// and dedicated service database names for PostgreSQL and MongoDB.
type AppConfig struct {
	Port             string `mapstructure:"port"`
	ServicePath      string `mapstructure:"servicePath"`
	PostgresDatabase string `mapstructure:"postgresDatabase"`
	MongoDatabase    string `mapstructure:"mongoDatabase"`
	PostgresEnabled  bool   `mapstructure:"postgresEnabled"`
	MongoEnabled     bool   `mapstructure:"mongoEnabled"`
}

func (a AppConfig) Redacted() AppConfig {
	return a
}

func (a AppConfig) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("port", a.Port),
		slog.String("servicePath", a.ServicePath),
		slog.String("postgresDatabase", a.PostgresDatabase),
		slog.String("mongoDatabase", a.MongoDatabase),
		slog.Bool("postgresEnabled", a.PostgresEnabled),
		slog.Bool("mongoEnabled", a.MongoEnabled),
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
	VaultPath := viper.GetString("VAULT_PATH")
	if VaultPath == "" {
		VaultPath = viper.GetString("VAULT_PATH_CARD")
	}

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
	if c.App.MongoEnabled {
		if strings.TrimSpace(c.Mongo.Host) == "" {
			problems = append(problems, "mongo host must not be empty")
		}
		if strings.TrimSpace(c.App.MongoDatabase) == "" {
			problems = append(problems, "mongo database must not be empty")
		}
		if c.Mongo.ConnectTimeout <= 0 {
			problems = append(problems, "mongo connect timeout must be greater than zero")
		}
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

	if c.App.PostgresEnabled {
		if strings.TrimSpace(c.Postgres.Host) == "" {
			problems = append(problems, "postgres.host must be set")
		}
		if c.Postgres.Port <= 0 {
			problems = append(problems, "postgres.port must be positive")
		}
		if strings.TrimSpace(c.App.PostgresDatabase) == "" {
			problems = append(problems, "postgres.database must be set")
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
	c.Mongo.Host = strings.TrimSpace(c.Mongo.Host)
	c.Mongo.Port = strings.TrimSpace(c.Mongo.Port)
	c.Mongo.EncryptedBasicAuth = strings.TrimSpace(c.Mongo.EncryptedBasicAuth)
	c.Mongo.AuthSource = strings.TrimSpace(c.Mongo.AuthSource)
	c.Mongo.Options = strings.TrimSpace(c.Mongo.Options)
	if c.Mongo.Host == "" {
		c.Mongo.Host = "localhost"
	}
	if c.Mongo.Port == "" {
		c.Mongo.Port = "27017"
	}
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
	c.Auth.InternalSyncSecret = strings.TrimSpace(c.Auth.InternalSyncSecret)
	c.Auth.SessionThreshold = strings.TrimSpace(c.Auth.SessionThreshold)
	c.Auth.TempSessionTimeout = strings.TrimSpace(c.Auth.TempSessionTimeout)
	c.Auth.ApproveSecret = strings.TrimSpace(c.Auth.ApproveSecret)
	if c.Auth.AccessTokenTTL == 0 {
		c.Auth.AccessTokenTTL = 15 * time.Minute
	}
	if c.Auth.RefreshTokenTTL == 0 {
		c.Auth.RefreshTokenTTL = 7 * 24 * time.Hour
	}

	// Postgres Defaults
	c.Postgres.Host = strings.TrimSpace(c.Postgres.Host)
	c.Postgres.SSLMode = strings.TrimSpace(c.Postgres.SSLMode)
	c.Postgres.EncryptedBasicAuth = strings.TrimSpace(c.Postgres.EncryptedBasicAuth)
	c.Postgres.Options = strings.TrimSpace(c.Postgres.Options)
	if c.Postgres.Host == "" {
		c.Postgres.Host = "localhost"
	}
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
	c.Crypto.ServerPrivateKey = strings.TrimSpace(c.Crypto.ServerPrivateKey)
	c.Crypto.ServerPublicKey = strings.TrimSpace(c.Crypto.ServerPublicKey)

	// SMS Defaults
	c.SMS.URL = strings.TrimSpace(c.SMS.URL)
	c.SMS.DashenSMSURL = strings.TrimSpace(c.SMS.DashenSMSURL)
	if c.SMS.URL == "" && c.SMS.DashenSMSURL != "" {
		c.SMS.URL = c.SMS.DashenSMSURL
	} else if c.SMS.DashenSMSURL == "" && c.SMS.URL != "" {
		c.SMS.DashenSMSURL = c.SMS.URL
	}
	if c.SMS.Timeout == 0 {
		c.SMS.Timeout = 10 * time.Second
	}

	// PushToken Defaults
	c.PushToken.PushTokenType = strings.TrimSpace(c.PushToken.PushTokenType)
	c.PushToken.PushTokenPrivateKey = strings.TrimSpace(c.PushToken.PushTokenPrivateKey)
	c.PushToken.PushTokenProjectId = strings.TrimSpace(c.PushToken.PushTokenProjectId)
	c.PushToken.PushTokenPrivateKeyId = strings.TrimSpace(c.PushToken.PushTokenPrivateKeyId)
	c.PushToken.PushTokenClientEmail = strings.TrimSpace(c.PushToken.PushTokenClientEmail)
	c.PushToken.PushTokenClientId = strings.TrimSpace(c.PushToken.PushTokenClientId)
	c.PushToken.PushTokenAuthURI = strings.TrimSpace(c.PushToken.PushTokenAuthURI)
	c.PushToken.PushTokenTokenURI = strings.TrimSpace(c.PushToken.PushTokenTokenURI)
	c.PushToken.PushTokenAuthProviderCertURL = strings.TrimSpace(c.PushToken.PushTokenAuthProviderCertURL)
	c.PushToken.PushTokenClientCertURL = strings.TrimSpace(c.PushToken.PushTokenClientCertURL)
	c.PushToken.PushTokenUniverseDomain = strings.TrimSpace(c.PushToken.PushTokenUniverseDomain)

	// Bank Defaults
	c.Bank.BaseURL = strings.TrimSpace(c.Bank.BaseURL)
	c.Bank.TokenURL = strings.TrimSpace(c.Bank.TokenURL)
	c.Bank.ClientID = strings.TrimSpace(c.Bank.ClientID)
	c.Bank.ClientSecret = strings.TrimSpace(c.Bank.ClientSecret)
	c.Bank.InstitutionID = strings.TrimSpace(c.Bank.InstitutionID)
	c.Bank.Scope = strings.TrimSpace(c.Bank.Scope)

	// Collections Defaults
	c.Collections.Users = strings.TrimSpace(c.Collections.Users)
	if c.Collections.Users == "" {
		c.Collections.Users = "users"
	}
	c.Collections.LinkedAccounts = strings.TrimSpace(c.Collections.LinkedAccounts)
	if c.Collections.LinkedAccounts == "" {
		c.Collections.LinkedAccounts = "linkedaccounts"
	}
	c.Collections.Notifications = strings.TrimSpace(c.Collections.Notifications)
	if c.Collections.Notifications == "" {
		c.Collections.Notifications = "inapps"
	}

	// App Defaults & Service-Specific Database Configuration
	c.App.Port = strings.TrimSpace(c.App.Port)
	c.App.ServicePath = strings.TrimSpace(c.App.ServicePath)
	c.App.PostgresDatabase = strings.TrimSpace(c.App.PostgresDatabase)
	c.App.MongoDatabase = strings.TrimSpace(c.App.MongoDatabase)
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

		// If k contains a dot, e.g. "http.basePath" or "mongo.uri"
		if strings.Contains(k, ".") {
			parts := strings.Split(k, ".")
			for i := 0; i < len(parts)-1; i++ {
				parts[i] = normalizeSectionKey(parts[i])
			}
			setPath(result, parts, v)
			continue
		}

		// Canonical DASHEN_SMS_URL / dashenSmsUrl routing
		if strings.EqualFold(k, "DASHEN_SMS_URL") || strings.EqualFold(k, "dashenSmsUrl") {
			setPath(result, []string{"sms", "dashenSmsUrl"}, v)
			setPath(result, []string{"sms", "url"}, v)
			continue
		}

		// Canonical Auth routing
		switch strings.ToUpper(k) {
		case "SESSION_THRESHOLD", "SESSIONTHRESHOLD":
			setPath(result, []string{"auth", "sessionThreshold"}, v)
			continue
		case "_TEMPSESSIONTIMEOUT", "TEMPSESSIONTIMEOUT", "TEMP_SESSION_TIMEOUT":
			setPath(result, []string{"auth", "tempSessionTimeout"}, v)
			continue
		case "APPROVE_SECRET", "APPROVESECRET":
			setPath(result, []string{"auth", "approveSecret"}, v)
			continue
		case "SERVER_PRIVATE_KEY", "SERVERPRIVATEKEY":
			setPath(result, []string{"crypto", "serverPrivateKey"}, v)
			continue
		case "SERVER_PUBLIC_KEY", "SERVERPUBLICKEY":
			setPath(result, []string{"crypto", "serverPublicKey"}, v)
			continue
		}

		// Canonical PushToken routing
		switch strings.ToUpper(k) {
		case "PUSH_TOKEN_TYPE", "PUSHTOKENTYPE":
			result["pushTokenType"] = v
			setPath(result, []string{"pushToken", "pushTokenType"}, v)
			continue
		case "PUSH_TOKEN_PRIVATE_KEY", "PUSHTOKENPRIVATEKEY":
			result["pushTokenPrivateKey"] = v
			setPath(result, []string{"pushToken", "pushTokenPrivateKey"}, v)
			continue
		case "PUSH_TOKEN_PROJECT_ID", "PUSHTOKENPROJECTID":
			result["pushTokenProjectId"] = v
			setPath(result, []string{"pushToken", "pushTokenProjectId"}, v)
			continue
		case "PUSH_TOKEN_PRIVATE_KEY_ID", "PUSHTOKENPRIVATEKEYID":
			result["pushTokenPrivateKeyId"] = v
			setPath(result, []string{"pushToken", "pushTokenPrivateKeyId"}, v)
			continue
		case "PUSH_TOKEN_CLIENT_EMAIL", "PUSHTOKENCLIENTEMAIL":
			result["pushTokenClientEmail"] = v
			setPath(result, []string{"pushToken", "pushTokenClientEmail"}, v)
			continue
		case "PUSH_TOKEN_CLIENT_ID", "PUSHTOKENCLIENTID":
			result["pushTokenClientId"] = v
			setPath(result, []string{"pushToken", "pushTokenClientId"}, v)
			continue
		case "PUSH_TOKEN_AUTH_URI", "PUSHTOKENAUTHURI":
			result["pushTokenAuthUri"] = v
			setPath(result, []string{"pushToken", "pushTokenAuthUri"}, v)
			continue
		case "PUSH_TOKEN_TOKEN_URI", "PUSHTOKENTOKENURI":
			result["pushTokenTokenUri"] = v
			setPath(result, []string{"pushToken", "pushTokenTokenUri"}, v)
			continue
		case "PUSH_TOKEN_AUTH_PROVIDER_CERT_URL", "PUSHTOKENAUTHPROVIDERCERTURL":
			result["pushTokenAuthProviderCertUrl"] = v
			setPath(result, []string{"pushToken", "pushTokenAuthProviderCertUrl"}, v)
			continue
		case "PUSH_TOKEN_CLIENT_CERT_URL", "PUSHTOKENCLIENTCERTURL":
			result["pushTokenClientCertUrl"] = v
			setPath(result, []string{"pushToken", "pushTokenClientCertUrl"}, v)
			continue
		case "PUSH_TOKEN_UNIVERSE_DOMAIN", "PUSHTOKENUNIVERSEDOMAIN":
			result["pushTokenUniverseDomain"] = v
			setPath(result, []string{"pushToken", "pushTokenUniverseDomain"}, v)
			continue
		}

		// Canonical Database routing (service-specific)
		switch strings.ToUpper(k) {
		case "POSTGRES_DATABASE_NAME", "DATABASE_NAME", "POSTGRES_DB", "PG_DATABASE", "POSTGRES_DATABASE", "APP_DATABASE", "APP_POSTGRES_DATABASE":
			setPath(result, []string{"app", "postgresDatabase"}, v)
			continue
		case "MONGODB_DBNAME", "MONGO_DBNAME", "MONGO_DATABASE", "MONGO_DB", "APP_MONGO_DATABASE":
			setPath(result, []string{"app", "mongoDatabase"}, v)
			continue
		case "POSTGRES_ENABLED", "DB_ENABLED", "APP_POSTGRES_ENABLED":
			setPath(result, []string{"app", "postgresEnabled"}, v)
			continue
		case "MONGO_ENABLED", "MONGODB_ENABLED", "APP_MONGO_ENABLED":
			setPath(result, []string{"app", "mongoEnabled"}, v)
			continue
		case "APP_PORT":
			setPath(result, []string{"app", "port"}, v)
			continue
		}

		// Canonical Bank routing
		switch strings.ToUpper(k) {
		case "BANK_BASE_URL", "BANKBASEURL":
			setPath(result, []string{"bank", "baseUrl"}, v)
			continue
		case "BANK_TOKEN_URL", "BANKTOKENURL":
			setPath(result, []string{"bank", "tokenUrl"}, v)
			continue
		case "BANK_CLIENT_ID", "BANKCLIENTID":
			setPath(result, []string{"bank", "clientId"}, v)
			continue
		case "BANK_CLIENT_SECRET", "BANKCLIENTSECRET":
			setPath(result, []string{"bank", "clientSecret"}, v)
			continue
		case "BANK_INSTITUTION_ID", "BANKINSTITUTIONID":
			setPath(result, []string{"bank", "institutionId"}, v)
			continue
		case "BANK_SCOPE", "BANKSCOPE":
			setPath(result, []string{"bank", "scope"}, v)
			continue
		}

		// Canonical Collections routing
		switch strings.ToUpper(k) {
		case "USERS_COLLECTION", "USERSCOLLECTION", "COLLECTIONS_USERS":
			setPath(result, []string{"collections", "users"}, v)
			continue
		case "LINKED_ACCOUNTS_COLLECTION", "LINKEDACCOUNTSCOLLECTION", "COLLECTIONS_LINKED_ACCOUNTS", "COLLECTIONS_LINKEDACCOUNTS":
			setPath(result, []string{"collections", "linkedAccounts"}, v)
			continue
		case "NOTIFICATION_COLLECTION", "NOTIFICATIONCOLLECTION", "NOTIFICATIONS_COLLECTION", "COLLECTIONS_NOTIFICATIONS":
			setPath(result, []string{"collections", "notifications"}, v)
			continue
		}

		result[k] = v
	}

	// Clean up any legacy "database" or "enabled" keys and normalize into service-specific config
	if appSec, ok := result["app"].(map[string]any); ok {
		if dbVal, exists := appSec["database"]; exists {
			if _, hasPg := appSec["postgresDatabase"]; !hasPg {
				appSec["postgresDatabase"] = dbVal
			}
			delete(appSec, "database")
		}
	}
	if mongoSec, ok := result["mongo"].(map[string]any); ok {
		if dbVal, exists := mongoSec["database"]; exists {
			setPath(result, []string{"app", "mongoDatabase"}, dbVal)
			delete(mongoSec, "database")
		}
		if enabledVal, exists := mongoSec["enabled"]; exists {
			if appSec, ok := result["app"].(map[string]any); ok {
				if _, hasEnabled := appSec["mongoEnabled"]; !hasEnabled {
					appSec["mongoEnabled"] = enabledVal
				}
			} else {
				setPath(result, []string{"app", "mongoEnabled"}, enabledVal)
			}
			delete(mongoSec, "enabled")
		}
	}
	if pgSec, ok := result["postgres"].(map[string]any); ok {
		if dbVal, exists := pgSec["database"]; exists {
			setPath(result, []string{"app", "postgresDatabase"}, dbVal)
			delete(pgSec, "database")
		}
		if enabledVal, exists := pgSec["enabled"]; exists {
			if appSec, ok := result["app"].(map[string]any); ok {
				if _, hasEnabled := appSec["postgresEnabled"]; !hasEnabled {
					appSec["postgresEnabled"] = enabledVal
				}
			} else {
				setPath(result, []string{"app", "postgresEnabled"}, enabledVal)
			}
			delete(pgSec, "enabled")
		}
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
	case "pushtoken", "push_token":
		return "pushToken"
	default:
		return lower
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
	if err := decoder.Decode(normalized); err != nil {
		return err
	}
	if cfg, ok := output.(*Config); ok {
		applyDefaults(cfg)
	}
	return nil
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
