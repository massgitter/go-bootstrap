package observability

import (
	"log/slog"
	"os"

	"go-bootstrap/internal/system/config"
)

func NewLogger(cfg config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{
		Level: cfg.LogLevel,
	}

	var handler slog.Handler
	if cfg.Environment.IsProduction() {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		handler = slog.NewTextHandler(os.Stdout, opts)
	}

	logger := slog.New(handler).With(
		"service", cfg.ServiceName,
		"env", cfg.Environment.String(),
	)
	slog.SetDefault(logger)
	return logger
}
