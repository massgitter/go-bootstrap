package middleware

import (
	"crypto/subtle"
	"fmt"
	"net/http"
	"strings"

	"go-bootstrap/internal/system/platform/crypto"
	"go-bootstrap/internal/system/platform/httpx"
)

// BasicAuthConfig holds configuration for the HTTP Basic Auth middleware.
type BasicAuthConfig struct {
	Username      string `json:"username,omitempty"`
	Password      string `json:"password,omitempty"`
	EncryptedAuth string `json:"encryptedAuth,omitempty"` // format: cipher.authTag
	SecretKey     string `json:"secretKey,omitempty"`
	IV            string `json:"iv,omitempty"`
}

// BasicAuth creates an HTTP Basic Authentication middleware.
// Credentials are resolved and decrypted once at startup time to avoid per-request decryption overhead.
func BasicAuth(cfg BasicAuthConfig, devBypass bool) (func(http.Handler) http.Handler, error) {
	username := strings.TrimSpace(cfg.Username)
	password := cfg.Password

	// If encrypted auth string is provided, decrypt it once at startup
	if strings.TrimSpace(cfg.EncryptedAuth) != "" {
		decUser, decPass, err := crypto.DecodeEncryptedBasicAuth(cfg.EncryptedAuth, cfg.SecretKey, cfg.IV)
		if err != nil {
			return nil, fmt.Errorf("decode basic auth credentials: %w", err)
		}
		username = decUser
		password = decPass
	}

	if username == "" && !devBypass {
		return nil, fmt.Errorf("basic auth username must not be empty")
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if devBypass && username == "" {
				next.ServeHTTP(w, r)
				return
			}

			user, pass, ok := r.BasicAuth()
			if !ok || !constantTimeEquals(user, username) || !constantTimeEquals(pass, password) {
				w.Header().Set("WWW-Authenticate", `Basic realm="Restricted"`)
				httpx.WriteJSON(w, r, http.StatusUnauthorized, map[string]string{
					"code":    "UNAUTHORIZED",
					"message": "Unauthorized",
				})
				return
			}

			next.ServeHTTP(w, r)
		})
	}, nil
}

func constantTimeEquals(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
