package app

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"go-bootstrap/internal/system/config"
	"go-bootstrap/internal/system/version"
)

func TestVerifyInfrastructureConnections_MissingDependencies(t *testing.T) {
	cfg := config.Config{
		App: config.AppConfig{PostgresEnabled: true},
	}
	logger := slog.Default()
	build := version.Info{ServiceName: "test-service"}

	// 1. Postgres missing
	deps := RuntimeDependencies{}
	app := New(cfg, logger, build, deps)
	err := app.VerifyInfrastructureConnections(context.Background())
	if err == nil {
		t.Fatal("expected error when postgres is nil, got nil")
	}
	if !strings.Contains(err.Error(), "postgresql") {
		t.Fatalf("expected error mentioning postgresql, got: %v", err)
	}

	// 2. App.Run aborts before starting http server if infrastructure is not established
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	runErr := app.Run(ctx)
	if runErr == nil {
		t.Fatal("expected app.Run to fail fast when infrastructure is missing, got nil")
	}
	if !strings.Contains(runErr.Error(), "pre-flight connection check failed") {
		t.Fatalf("expected pre-flight connection check failure, got: %v", runErr)
	}
}
