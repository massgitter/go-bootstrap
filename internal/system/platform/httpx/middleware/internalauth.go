package middleware

import (
	"crypto/subtle"
	"net/http"

	apperrors "go-bootstrap/internal/system/errors"
	"go-bootstrap/internal/system/platform/httpx"
)

const InternalSecretHeader = "X-Internal-Sync-Secret"

func RequireInternalSecret(secret string) func(http.Handler) http.Handler {
	secretBytes := []byte(secret)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			provided := []byte(r.Header.Get(InternalSecretHeader))
			if len(provided) == 0 || subtle.ConstantTimeCompare(provided, secretBytes) != 1 {
				httpx.WriteApplicationError(w, r, apperrors.Unauthorized(apperrors.CodeUnauthorized, "invalid or missing internal sync secret", nil))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
