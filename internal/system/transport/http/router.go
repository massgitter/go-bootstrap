// Package http is the shared HTTP transport layer: it builds the chi router, wires
// cross-cutting middleware, exposes /live and /ready, and mounts every module's own routes via
// the Registrar interface.
package http

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"go-bootstrap/internal/system/config"
	"go-bootstrap/internal/system/health"
	appmiddleware "go-bootstrap/internal/system/platform/httpx/middleware"
)

type Registrar interface {
	RegisterRoutes(router chi.Router)
}

type Dependencies struct {
	Config         config.Config
	Logger         *slog.Logger
	Health         *health.Service
	Registrars     []Registrar
	RateLimitStore appmiddleware.RateLimitStore
	ServicePath    string
}

func NewRouter(deps Dependencies) http.Handler {
	router := chi.NewRouter()

	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}

	router.Use(appmiddleware.RequestID)
	router.Use(appmiddleware.Recovery(logger))
	router.Use(appmiddleware.Logging(logger))
	router.Use(appmiddleware.SecurityHeaders)
	router.Use(appmiddleware.CORS(deps.Config.HTTP.AllowedOrigins))
	router.Use(appmiddleware.MaxBytesBody(deps.Config.HTTP.MaxRequestBodyBytes))
	if deps.Config.HTTP.RateLimitPerMinute > 0 && deps.RateLimitStore != nil {
		router.Use(appmiddleware.RateLimit(deps.Config.HTTP.RateLimitPerMinute, deps.RateLimitStore))
	}

	livenessHandler := func(w http.ResponseWriter, r *http.Request) {
		if deps.Health == nil {
			writeJSON(w, http.StatusOK, map[string]string{"status": "alive"})
			return
		}
		writeJSON(w, http.StatusOK, deps.Health.Liveness())
	}
	readinessHandler := func(w http.ResponseWriter, r *http.Request) {
		if deps.Health == nil {
			writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
			return
		}
		report := deps.Health.Readiness(r.Context())
		status := http.StatusOK
		if report.Status != "ready" {
			status = http.StatusServiceUnavailable
		}
		writeJSON(w, status, report)
	}

	cryptoHandler := NewCryptoHandler(deps.Config, logger)

	registerHealthRoutes := func(r chi.Router) {
		r.Get("/live", livenessHandler)
		r.Get("/ready", readinessHandler)
		r.Get("/health", readinessHandler)
		r.Get("/health-check", readinessHandler)
	}

	// Always expose health probes at root level (for Kubernetes/container probes, load balancers, etc.)
	registerHealthRoutes(router)

	registerAppRoutes := func(r chi.Router) {
		cryptoHandler.RegisterRoutes(r)
		for _, registrar := range deps.Registrars {
			registrar.RegisterRoutes(r)
		}
	}

	// RoutePrefix combines the shared BasePath (e.g. "/v2.0/chatbirrapi")
	// with the service-specific path (e.g. "kiosk"), producing e.g. "/v2.0/chatbirrapi/kiosk".
	routePrefix := deps.Config.HTTP.RoutePrefix(deps.ServicePath)
	if routePrefix != "" {
		router.Route(routePrefix, func(r chi.Router) {
			registerHealthRoutes(r)
			registerAppRoutes(r)
		})
	} else {
		registerAppRoutes(router)
	}

	return router
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
