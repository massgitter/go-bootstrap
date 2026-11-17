package middleware

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	apperrors "go-bootstrap/internal/system/errors"
	platformcache "go-bootstrap/internal/system/platform/cache"
	"go-bootstrap/internal/system/platform/httpx"
)

const (
	tokenTypeAccess  = "access"
	tokenTypeRefresh = "refresh"
)

type Claims struct {
	Role string `json:"role"`
	Type string `json:"typ"`
	jwt.RegisteredClaims
}

type Authenticator struct {
	secret      []byte
	revocations platformcache.Cache[bool]
}

func NewAuthenticator(secret string, revocations platformcache.Cache[bool]) *Authenticator {
	return &Authenticator{secret: []byte(secret), revocations: revocations}
}

func (a *Authenticator) sign(userID, role, tokenType string, ttl time.Duration) (string, time.Time, error) {
	now := time.Now().UTC()
	expiresAt := now.Add(ttl)
	claims := Claims{
		Role: role,
		Type: tokenType,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        uuid.NewString(),
			Subject:   userID,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	signed, err := token.SignedString(a.secret)
	if err != nil {
		return "", time.Time{}, err
	}
	return signed, expiresAt, nil
}

func (a *Authenticator) Issue(userID, role string, ttl time.Duration) (string, time.Time, error) {
	return a.sign(userID, role, tokenTypeAccess, ttl)
}

func (a *Authenticator) IssueRefresh(userID, role string, ttl time.Duration) (string, time.Time, error) {
	return a.sign(userID, role, tokenTypeRefresh, ttl)
}

func (a *Authenticator) parse(tokenString string) (*Claims, error) {
	claims := &Claims{}
	token, err := jwt.ParseWithClaims(tokenString, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, jwt.ErrTokenSignatureInvalid
		}
		return a.secret, nil
	})
	if err != nil || !token.Valid {
		return nil, apperrors.Unauthorized(apperrors.CodeUnauthorized, "invalid or expired token", err)
	}
	return claims, nil
}

func (a *Authenticator) Verify(tokenString string) (*Claims, error) {
	claims, err := a.parse(tokenString)
	if err != nil {
		return nil, err
	}
	if claims.Type == tokenTypeRefresh {
		return nil, apperrors.Unauthorized(apperrors.CodeUnauthorized, "a refresh token cannot be used as an access token", nil)
	}
	return claims, nil
}

func (a *Authenticator) VerifyRefresh(ctx context.Context, tokenString string) (*Claims, error) {
	claims, err := a.parse(tokenString)
	if err != nil {
		return nil, err
	}
	if claims.Type != tokenTypeRefresh {
		return nil, apperrors.Unauthorized(apperrors.CodeUnauthorized, "not a refresh token", nil)
	}
	if a.revocations != nil {
		if revoked, _ := a.revocations.Get(ctx, claims.ID); revoked {
			return nil, apperrors.Unauthorized(apperrors.CodeUnauthorized, "this refresh token has been revoked", nil)
		}
	}
	return claims, nil
}

func (a *Authenticator) RevokeRefreshToken(ctx context.Context, tokenString string) error {
	claims, err := a.parse(tokenString)
	if err != nil {
		return err
	}
	if claims.Type != tokenTypeRefresh {
		return apperrors.Unauthorized(apperrors.CodeUnauthorized, "not a refresh token", nil)
	}

	remaining := time.Until(claims.ExpiresAt.Time)
	if remaining <= 0 {
		return nil
	}
	if a.revocations != nil {
		a.revocations.Set(ctx, claims.ID, true, remaining)
	}
	return nil
}

func (a *Authenticator) RequireIdentity() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := bearerToken(r)
			if token == "" {
				httpx.WriteApplicationError(w, r, apperrors.Unauthorized(apperrors.CodeUnauthorized, "authorization bearer token is required", nil))
				return
			}

			claims, err := a.Verify(token)
			if err != nil {
				httpx.WriteApplicationError(w, r, err)
				return
			}

			ctx := httpx.WithActor(r.Context(), httpx.Actor{ID: claims.Subject, Role: claims.Role})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func bearerToken(r *http.Request) string {
	header := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(header, prefix))
}
