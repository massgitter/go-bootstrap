package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"go-bootstrap/internal/system/config"
	"go-bootstrap/internal/system/health"
	httptransport "go-bootstrap/internal/system/transport/http"
	"go-bootstrap/internal/system/version"
)

type App struct {
	config        config.Config
	dependencies  RuntimeDependencies
	logger        *slog.Logger
	server        *http.Server
	healthService *health.Service
}

func New(cfg config.Config, logger *slog.Logger, build version.Info, deps RuntimeDependencies, addr ...string) *App {
	healthService := health.NewService(build.ServiceName, cfg.Environment.String(), build)
	registerInfrastructureReadiness(healthService, deps)

	router := httptransport.NewRouter(httptransport.Dependencies{
		Config:         cfg,
		Logger:         logger,
		Health:         healthService,
		Registrars:     deps.Registrars,
		RateLimitStore: newRateLimitStore(deps),
	})

	serverAddr := cfg.HTTP.Address()
	if len(addr) > 0 && addr[0] != "" {
		serverAddr = addr[0]
	}

	server := &http.Server{
		Addr:              serverAddr,
		Handler:           router,
		ReadTimeout:       cfg.HTTP.ReadTimeout,
		ReadHeaderTimeout: cfg.HTTP.ReadHeaderTimeout,
		WriteTimeout:      cfg.HTTP.WriteTimeout,
		IdleTimeout:       cfg.HTTP.IdleTimeout,
	}

	return &App{
		config:        cfg,
		dependencies:  deps,
		logger:        logger,
		server:        server,
		healthService: healthService,
	}
}

func (a *App) SetAddr(addr string) {
	a.server.Addr = addr
}

func (a *App) ListenAddr() string {
	return a.server.Addr
}

func (a *App) Run(ctx context.Context) error {
	if a.dependencies.Scheduler != nil {
		a.dependencies.Scheduler.Start()
	}

	errCh := make(chan error, 1)

	go func() {
		a.logger.Info("http server starting", "address", a.server.Addr)
		if err := a.server.ListenAndServe(); err != nil {
			errCh <- err
		}
	}()

	select {
	case <-ctx.Done():
		a.logger.Info("shutdown signal received")

		shutdownCtx, cancel := context.WithTimeout(context.Background(), a.config.ShutdownTimeout)
		defer cancel()

		if err := a.server.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown http server: %w", err)
		}
		if err := closeRuntimeDependencies(shutdownCtx, a.dependencies); err != nil {
			return fmt.Errorf("close runtime dependencies: %w", err)
		}

		a.logger.Info("http server stopped gracefully")
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return fmt.Errorf("run http server: %w", err)
	}
}
