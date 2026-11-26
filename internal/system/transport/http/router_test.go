package http

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"go-bootstrap/internal/system/config"
	"go-bootstrap/internal/system/health"
	"go-bootstrap/internal/system/version"
)

type dummyRegistrar struct{}

func (d dummyRegistrar) RegisterRoutes(router chi.Router) {
	router.Get("/dummy", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok-dummy"))
	})
}

func TestNewRouter_WithBasePath(t *testing.T) {
	cfg := config.Config{
		HTTP: config.HTTPConfig{
			BasePath:    "http://localhost:4111/v2.0/chatbirrapi",
			ServicePath: "mastercard",
		},
		Crypto: config.CryptoConfig{
			PWDSecretKey: "01234567890123456789012345678901",
			PWDiv:        "123456789012",
		},
	}

	buildInfo := version.Info{
		Version:     "1.0.0",
		ServiceName: "superapp-card",
	}
	healthSvc := health.NewService("superapp-card", "development", buildInfo)

	router := NewRouter(Dependencies{
		Config:     cfg,
		Health:     healthSvc,
		Registrars: []Registrar{dummyRegistrar{}},
	})

	testCases := []struct {
		name           string
		method         string
		path           string
		expectedStatus int
	}{
		// Root mounts: health probes are always accessible at root even when BasePath is configured,
		// while domain routes remain strictly under the BasePath prefix.
		{name: "root liveness", method: http.MethodGet, path: "/live", expectedStatus: http.StatusOK},
		{name: "root readiness", method: http.MethodGet, path: "/ready", expectedStatus: http.StatusOK},
		{name: "root health", method: http.MethodGet, path: "/health", expectedStatus: http.StatusOK},
		{name: "root health-check", method: http.MethodGet, path: "/health-check", expectedStatus: http.StatusOK},
		{name: "root dummy registrar 404", method: http.MethodGet, path: "/dummy", expectedStatus: http.StatusNotFound},

		// BasePath prefixed mounts
		{name: "prefixed liveness", method: http.MethodGet, path: "/v2.0/chatbirrapi/mastercard/live", expectedStatus: http.StatusOK},
		{name: "prefixed readiness", method: http.MethodGet, path: "/v2.0/chatbirrapi/mastercard/ready", expectedStatus: http.StatusOK},
		{name: "prefixed health", method: http.MethodGet, path: "/v2.0/chatbirrapi/mastercard/health", expectedStatus: http.StatusOK},
		{name: "prefixed health-check", method: http.MethodGet, path: "/v2.0/chatbirrapi/mastercard/health-check", expectedStatus: http.StatusOK},
		{name: "prefixed dummy registrar", method: http.MethodGet, path: "/v2.0/chatbirrapi/mastercard/dummy", expectedStatus: http.StatusOK},

		// BasePath crypto encrypt endpoint
		{name: "prefixed crypto encrypt", method: http.MethodPost, path: "/v2.0/chatbirrapi/mastercard/crypto/encrypt-basic-auth", expectedStatus: http.StatusOK},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			var body []byte
			if tc.method == http.MethodPost {
				body, _ = json.Marshal(map[string]string{
					"username": "dashen-bank_44cc",
					"password": "secretpassword",
				})
			}
			req := httptest.NewRequest(tc.method, tc.path, bytes.NewReader(body))
			if tc.method == http.MethodPost {
				req.Header.Set("Content-Type", "application/json")
			}
			rec := httptest.NewRecorder()

			router.ServeHTTP(rec, req)

			if rec.Code != tc.expectedStatus {
				t.Fatalf("%s %s expected status %d, got %d, body: %s", tc.method, tc.path, tc.expectedStatus, rec.Code, rec.Body.String())
			}
		})
	}
}

func TestNewRouter_WithoutBasePath(t *testing.T) {
	cfg := config.Config{
		HTTP: config.HTTPConfig{
			BasePath: "",
		},
	}
	buildInfo := version.Info{
		Version:     "1.0.0",
		ServiceName: "superapp-card",
	}
	healthSvc := health.NewService("superapp-card", "development", buildInfo)

	router := NewRouter(Dependencies{
		Config:     cfg,
		Health:     healthSvc,
		Registrars: []Registrar{dummyRegistrar{}},
	})

	// Root routes work
	req := httptest.NewRequest(http.MethodGet, "/live", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	// Prefixed path returns 404 since no BasePath configured
	req404 := httptest.NewRequest(http.MethodGet, "/v2.0/chatbirrapi/mastercard/live", nil)
	rec404 := httptest.NewRecorder()
	router.ServeHTTP(rec404, req404)
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec404.Code)
	}
}

func TestNewRouter_WithDependencyServicePath(t *testing.T) {
	cfg := config.Config{
		HTTP: config.HTTPConfig{
			BasePath: "/v2.0/chatbirrapi",
		},
	}
	buildInfo := version.Info{
		Version:     "1.0.0",
		ServiceName: "superapp-kiosk-aop",
	}
	healthSvc := health.NewService("superapp-kiosk-aop", "development", buildInfo)

	router := NewRouter(Dependencies{
		Config:      cfg,
		Health:      healthSvc,
		Registrars:  []Registrar{dummyRegistrar{}},
		ServicePath: "kiosk",
	})

	req := httptest.NewRequest(http.MethodGet, "/v2.0/chatbirrapi/kiosk/live", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 at concatenated /v2.0/chatbirrapi/kiosk/live, got %d", rec.Code)
	}

	req404 := httptest.NewRequest(http.MethodGet, "/v2.0/chatbirrapi/live", nil)
	rec404 := httptest.NewRecorder()
	router.ServeHTTP(rec404, req404)
	if rec404.Code != http.StatusNotFound {
		t.Fatalf("expected 404 at /v2.0/chatbirrapi/live without service path, got %d", rec404.Code)
	}
}
