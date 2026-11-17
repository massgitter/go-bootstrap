package middleware

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"

	apperrors "go-bootstrap/internal/system/errors"
	"go-bootstrap/internal/system/platform/httpx"
)

func Recovery(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					stack := string(debug.Stack())
					logger.Error("panic recovered",
						"error", fmt.Sprint(rec),
						"path", r.URL.Path,
						"method", r.Method,
						"stack", stack,
					)
					err := apperrors.Internal(apperrors.CodeInternal, "Internal server error", nil)
					httpx.WriteApplicationError(w, r, err)
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}
