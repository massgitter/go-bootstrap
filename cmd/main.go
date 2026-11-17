package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"go-bootstrap/internal/system/app"
	"go-bootstrap/internal/system/config"
	"go-bootstrap/internal/system/platform/observability"
	"go-bootstrap/internal/system/version"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		slog.Error("failed to load configuration", "error", err)
		os.Exit(1)
	}

	build := version.Current()
	logger := observability.NewLogger(build.ServiceName, *cfg)

	logger.Info("starting application",
		"version", build.Version,
		"commit", build.GitCommit,
		"env", cfg.Environment,
	)

	dependencies, err := app.BootstrapRuntimeDependencies(ctx, *cfg, logger)
	if err != nil {
		logger.Error("failed to bootstrap runtime dependencies", "error", err)
		os.Exit(1)
	}

	application := app.New(*cfg, logger, build, dependencies)

	if err := application.Run(ctx); err != nil {
		logger.Error("application stopped with error", "error", err)
		os.Exit(1)
	}
}
