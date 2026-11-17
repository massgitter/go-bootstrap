package middleware

import (
	"log/slog"
	"net/http"
	"time"

	"go-bootstrap/internal/system/platform/httpx"
)

type statusResponseWriter struct {
	http.ResponseWriter
	statusCode int
}

func (w *statusResponseWriter) WriteHeader(code int) {
	w.statusCode = code
	w.ResponseWriter.WriteHeader(code)
}

func Logging(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			wrapped := &statusResponseWriter{ResponseWriter: w, statusCode: http.StatusOK}
			ctx, detail := httpx.WithErrorDetail(r.Context())

			next.ServeHTTP(wrapped, r.WithContext(ctx))

			duration := time.Since(start)
			requestID := httpx.RequestIDFromContext(ctx)

			attrs := []any{
				"method", r.Method,
				"path", r.URL.Path,
				"status", wrapped.statusCode,
				"duration_ms", duration.Milliseconds(),
				"request_id", requestID,
				"remote_addr", r.RemoteAddr,
			}

			if detail != nil && detail.Code != "" {
				attrs = append(attrs, "error_code", detail.Code, "error_message", detail.Message)
			}

			if wrapped.statusCode >= 500 {
				logger.Error("http request error", attrs...)
			} else if wrapped.statusCode >= 400 {
				logger.Warn("http request warning", attrs...)
			} else {
				logger.Info("http request", attrs...)
			}
		})
	}
}
