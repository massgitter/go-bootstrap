// Package postgres owns PostgreSQL connection lifecycle, connection pooling, and health checks via GORM.
package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"os"
	"strings"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"go-bootstrap/internal/system/config"
	"go-bootstrap/internal/system/platform/crypto"
)

// BuildPostgresDSN generates the PostgreSQL connection string.
// If EncryptedBasicAuth is set, it decrypts the credentials using the provided vault keys.
func BuildPostgresDSN(cfg config.PostgresConfig, vaultKeys ...string) (string, error) {
	if strings.TrimSpace(cfg.URI) != "" {
		uri := cfg.URI
		if cfg.Database != "" {
			uri = strings.Replace(uri, "[PG_DB]", cfg.Database, 1)
		}
		return uri, nil
	}

	user := cfg.User
	password := cfg.Password

	if strings.TrimSpace(cfg.EncryptedBasicAuth) != "" {
		var secretKey, iv string
		if len(vaultKeys) >= 2 {
			secretKey, iv = vaultKeys[0], vaultKeys[1]
		}
		if secretKey == "" || iv == "" {
			return "", errors.New("POSTGRES_DATABASE_BASICAUTH provided but secret key or IV is missing")
		}

		u, p, err := crypto.DecodeEncryptedBasicAuth(cfg.EncryptedBasicAuth, secretKey, iv)
		if err != nil {
			return "", fmt.Errorf("failed to decode POSTGRES_DATABASE_BASICAUTH: %w", err)
		}
		user = u
		password = p
	}

	ssl := cfg.SSLMode
	if ssl == "" {
		ssl = "disable"
	}

	dsn := fmt.Sprintf("host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
		cfg.Host, cfg.Port, user, password, cfg.Database, ssl)
	if cfg.Options != "" {
		dsn += " " + cfg.Options
	}

	return dsn, nil
}

// Open establishes a GORM PostgreSQL connection with production connection pooling,
// slow query thresholding, and IgnoreRecordNotFoundError: true to prevent error log noise.
func Open(ctx context.Context, cfg config.PostgresConfig, logger *slog.Logger, vaultKeys ...string) (*gorm.DB, error) {
	dsn, err := BuildPostgresDSN(cfg, vaultKeys...)
	if err != nil {
		return nil, fmt.Errorf("build postgres DSN: %w", err)
	}

	gormLevel := gormlogger.Warn
	if logger != nil && logger.Enabled(ctx, slog.LevelDebug) {
		gormLevel = gormlogger.Info
	}

	gormConfig := &gorm.Config{
		Logger: gormlogger.New(
			log.New(os.Stdout, "\r\n", log.LstdFlags),
			gormlogger.Config{
				SlowThreshold:             time.Second,
				LogLevel:                  gormLevel,
				IgnoreRecordNotFoundError: true, // Prevents spamming error logs for standard ErrRecordNotFound
				Colorful:                  false,
			},
		),
		NowFunc: func() time.Time {
			return time.Now().UTC()
		},
	}

	db, err := gorm.Open(postgres.Open(dsn), gormConfig)
	if err != nil {
		return nil, fmt.Errorf("open postgres connection: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("get underlying sql.DB: %w", err)
	}

	if cfg.MaxOpenConns > 0 {
		sqlDB.SetMaxOpenConns(cfg.MaxOpenConns)
	}
	if cfg.MaxIdleConns > 0 {
		sqlDB.SetMaxIdleConns(cfg.MaxIdleConns)
	}
	if cfg.ConnMaxLifetime > 0 {
		sqlDB.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	}
	if cfg.ConnMaxIdleTime > 0 {
		sqlDB.SetConnMaxIdleTime(cfg.ConnMaxIdleTime)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if err := sqlDB.PingContext(pingCtx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}

	return db, nil
}

// Close gracefully closes the underlying sql.DB connection.
func Close(db *gorm.DB) error {
	if db == nil {
		return nil
	}
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

// HealthChecker implements the health.Checker interface for PostgreSQL readiness probes.
type HealthChecker struct {
	db *gorm.DB
}

func NewHealthChecker(db *gorm.DB) *HealthChecker {
	return &HealthChecker{db: db}
}

func (h *HealthChecker) Name() string {
	return "postgres"
}

func (h *HealthChecker) Check(ctx context.Context) error {
	if h.db == nil {
		return fmt.Errorf("postgres connection is nil")
	}
	sqlDB, err := h.db.DB()
	if err != nil {
		return fmt.Errorf("postgres get sql.DB: %w", err)
	}
	if err := sqlDB.PingContext(ctx); err != nil {
		return fmt.Errorf("postgres ping: %w", err)
	}
	return nil
}

// Ensure interface satisfaction at compile time.
var _ interface {
	Name() string
	Check(ctx context.Context) error
} = (*HealthChecker)(nil)

// UnderlyingDB extracts *sql.DB safely.
func UnderlyingDB(db *gorm.DB) (*sql.DB, error) {
	if db == nil {
		return nil, fmt.Errorf("nil gorm.DB")
	}
	return db.DB()
}
