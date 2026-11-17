package observability

import (
	"log/slog"
	"os"

	"go-bootstrap/internal/system/config"
)

func NewLogger(serviceName string, cfg config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{
		Level: cfg.LogLevel,
	}

	var handler slog.Handler
	if cfg.Environment.IsProduction() {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		handler = slog.NewTextHandler(os.Stdout, opts)
	}

	attrs := []any{"env", cfg.Environment.String()}
	if serviceName != "" {
		attrs = append(attrs, "service", serviceName)
	}

	logger := slog.New(handler).With(attrs...)
	slog.SetDefault(logger)
	return logger
}
