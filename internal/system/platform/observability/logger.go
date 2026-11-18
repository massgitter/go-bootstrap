package observability

import (
	"log/slog"
	"os"
	"strings"

	"go-bootstrap/internal/system/config"
)

var sensitiveKeyPatterns = []string{
	"password",
	"secret",
	"token",
	"jwt",
	"basicauth",
	"credential",
	"private_key",
	"privatekey",
	"authorization",
	"api_key",
	"apikey",
	"pwd",
}

// RedactSensitiveAttr intercepts and masks sensitive attributes in structured logs.
func RedactSensitiveAttr(groups []string, a slog.Attr) slog.Attr {
	keyLower := strings.ToLower(a.Key)
	for _, pattern := range sensitiveKeyPatterns {
		if strings.Contains(keyLower, pattern) {
			if a.Value.Kind() == slog.KindString && a.Value.String() != "" {
				return slog.String(a.Key, config.RedactedPlaceholder)
			}
		}
	}
	if strings.Contains(keyLower, "uri") || strings.Contains(keyLower, "url") || strings.Contains(keyLower, "dsn") {
		if a.Value.Kind() == slog.KindString && a.Value.String() != "" {
			return slog.String(a.Key, config.MaskURI(a.Value.String()))
		}
	}
	return a
}

func NewLogger(serviceName string, cfg config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{
		Level:       cfg.LogLevel,
		ReplaceAttr: RedactSensitiveAttr,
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
