package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	platformcache "go-bootstrap/internal/system/platform/cache"
	"go-bootstrap/internal/system/platform/httpx"
)

func TestAuthenticator(t *testing.T) {
	revocations := platformcache.NewCache[bool](nil, "", true, time.Minute, 100)
	auth := NewAuthenticator("super-secret-test-key", revocations)

	// Access token flow
	accessToken, _, err := auth.Issue("user-123", "admin", time.Hour)
	if err != nil {
		t.Fatalf("issue access token failed: %v", err)
	}

	claims, err := auth.Verify(accessToken)
	if err != nil {
		t.Fatalf("verify access token failed: %v", err)
	}
	if claims.Subject != "user-123" || claims.Role != "admin" {
		t.Fatalf("claims mismatch: %+v", claims)
	}

	// Refresh token flow
	refreshToken, _, err := auth.IssueRefresh("user-123", "admin", time.Hour)
	if err != nil {
		t.Fatalf("issue refresh token failed: %v", err)
	}

	// Verify that refresh token cannot be used as an access token
	if _, err := auth.Verify(refreshToken); err == nil {
		t.Fatal("expected refresh token to fail access verification")
	}

	// Verify refresh token
	ctx := context.Background()
	refClaims, err := auth.VerifyRefresh(ctx, refreshToken)
	if err != nil {
		t.Fatalf("verify refresh failed: %v", err)
	}
	if refClaims.Subject != "user-123" {
		t.Fatalf("ref claims mismatch: %+v", refClaims)
	}

	// Revoke refresh token
	if err := auth.RevokeRefreshToken(ctx, refreshToken); err != nil {
		t.Fatalf("revoke failed: %v", err)
	}
	if _, err := auth.VerifyRefresh(ctx, refreshToken); err == nil {
		t.Fatal("expected revoked refresh token to fail verification")
	}

	// Middleware test
	handler := auth.RequireIdentity()(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actor, ok := httpx.ActorFromContext(r.Context())
		if !ok || actor.ID != "user-123" {
			t.Fatalf("actor not found or mismatch: %+v", actor)
		}
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/secure", nil)
	req.Header.Set("Authorization", "Bearer "+accessToken)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}
