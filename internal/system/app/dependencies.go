package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	itemapp "go-bootstrap/internal/modules/item/application"
	itemdomain "go-bootstrap/internal/modules/item/domain"
	itemcache "go-bootstrap/internal/modules/item/repository/cache"
	itemmongo "go-bootstrap/internal/modules/item/repository/mongo"
	itemhttp "go-bootstrap/internal/modules/item/transport/http"
	"go-bootstrap/internal/system/config"
	"go-bootstrap/internal/system/health"
	rediscache "go-bootstrap/internal/system/platform/cache/redis"
	"go-bootstrap/internal/system/platform/httpx/middleware"
	"go-bootstrap/internal/system/platform/persistence/mongodb"
	"go-bootstrap/internal/system/platform/persistence/postgres"
	"go-bootstrap/internal/system/scheduler"
	httptransport "go-bootstrap/internal/system/transport/http"

	"gorm.io/gorm"
)

type shutdownFunc func(context.Context) error

type RuntimeDependencies struct {
	Mongo         *mongodb.Client
	Postgres      *gorm.DB
	Redis         *rediscache.Client
	Scheduler     *scheduler.Scheduler
	Authenticator *middleware.Authenticator
	BasicAuth     func(http.Handler) http.Handler
	Registrars    []httptransport.Registrar
	ShutdownFunc  []shutdownFunc
}

func registerInfrastructureReadiness(healthService *health.Service, deps RuntimeDependencies) {
	if deps.Mongo != nil {
		healthService.Register(health.CheckerFunc{
			CheckerName: "mongodb",
			Run:         deps.Mongo.PingContext,
		})
	}
	if deps.Postgres != nil {
		healthService.Register(postgres.NewHealthChecker(deps.Postgres))
	}
	if deps.Redis != nil {
		healthService.Register(health.CheckerFunc{
			CheckerName: "redis",
			Run:         deps.Redis.Ping,
		})
	}
}

func BootstrapRuntimeDependencies(ctx context.Context, cfg config.Config, logger *slog.Logger) (RuntimeDependencies, error) {
	deps, err := BootstrapInfrastructureDependencies(ctx, cfg)
	if err != nil {
		return RuntimeDependencies{}, err
	}
	if err := RegisterRuntimeModules(ctx, cfg, logger, &deps); err != nil {
		return RuntimeDependencies{}, err
	}
	return deps, nil
}

func BootstrapInfrastructureDependencies(ctx context.Context, cfg config.Config) (RuntimeDependencies, error) {
	deps := RuntimeDependencies{}

	// 1. Connect MongoDB
	client, err := mongodb.Connect(ctx, cfg.Mongo, cfg.Crypto.PWDSecretKey, cfg.Crypto.PWDiv)
	if err != nil {
		return RuntimeDependencies{}, fmt.Errorf("bootstrap mongodb: %w", err)
	}
	deps.Mongo = client
	deps.ShutdownFunc = append(deps.ShutdownFunc, client.Close)

	// 2. Connect PostgreSQL (when enabled)
	if cfg.Postgres.Enabled {
		pgDB, err := postgres.Open(ctx, cfg.Postgres, nil, cfg.Crypto.PWDSecretKey, cfg.Crypto.PWDiv)
		if err != nil {
			return RuntimeDependencies{}, fmt.Errorf("bootstrap postgres: %w", err)
		}
		deps.Postgres = pgDB
		deps.ShutdownFunc = append(deps.ShutdownFunc, func(context.Context) error {
			return postgres.Close(pgDB)
		})
	}

	// 3. Connect Redis (optional)
	if cfg.Cache.Redis.Enabled {
		redisClient, err := rediscache.Connect(ctx, cfg.Cache.Redis, cfg.Crypto.PWDSecretKey, cfg.Crypto.PWDiv)
		if err != nil {
			return RuntimeDependencies{}, fmt.Errorf("bootstrap redis: %w", err)
		}
		deps.Redis = redisClient
		deps.ShutdownFunc = append(deps.ShutdownFunc, func(context.Context) error { return redisClient.Close() })
	}

	// 4. Background Scheduler
	sched := scheduler.New(nil)
	deps.Scheduler = sched
	deps.ShutdownFunc = append(deps.ShutdownFunc, sched.Stop)

	// 5. Authenticator with token revocation cache
	revocations := newModuleCache[bool](&deps, cfg, "auth:revoked-token:")
	deps.Authenticator = middleware.NewAuthenticator(cfg.Auth.JWTSecret, revocations)

	// 6. Basic Auth middleware (when configured)
	if cfg.BasicAuth.Username != "" || cfg.BasicAuth.EncryptedAuth != "" {
		basicAuthMw, err := middleware.BasicAuth(middleware.BasicAuthConfig{
			Username:      cfg.BasicAuth.Username,
			Password:      cfg.BasicAuth.Password,
			EncryptedAuth: cfg.BasicAuth.EncryptedAuth,
			SecretKey:     cfg.Crypto.PWDSecretKey,
			IV:            cfg.Crypto.PWDiv,
		}, cfg.Environment.IsDevelopment())
		if err != nil {
			return RuntimeDependencies{}, fmt.Errorf("bootstrap basic auth: %w", err)
		}
		deps.BasicAuth = basicAuthMw
	}

	return deps, nil
}

func RegisterRuntimeModules(ctx context.Context, cfg config.Config, logger *slog.Logger, deps *RuntimeDependencies) error {
	// Item Module wiring
	itemRepository := itemmongo.NewItemRepository(deps.Mongo.Database())
	if err := itemRepository.EnsureIndexes(ctx); err != nil {
		return fmt.Errorf("ensure item indexes: %w", err)
	}

	var itemRepo itemapp.Repository = itemRepository
	if cachingEnabled(cfg) {
		itemEntities := newModuleCache[itemdomain.Item](deps, cfg, "item:entity:")
		itemPages := newModuleCache[[]itemdomain.Item](deps, cfg, "item:page:")
		itemCounts := newModuleCache[int64](deps, cfg, "item:count:")
		itemRepo = itemcache.NewItemRepository(itemRepository, itemEntities, itemPages, itemCounts, EntityCacheTTL, ListCacheTTL)
	}

	itemService := itemapp.NewService(itemRepo)
	itemHandler := itemhttp.NewHandler(logger, itemService, deps.Authenticator)
	deps.Registrars = append(deps.Registrars, itemHandler)

	return nil
}

func closeRuntimeDependencies(ctx context.Context, deps RuntimeDependencies) error {
	var shutdownErr error
	for _, hook := range deps.ShutdownFunc {
		shutdownErr = errors.Join(shutdownErr, hook(ctx))
	}
	return shutdownErr
}
