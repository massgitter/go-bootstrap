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
		writeJSON(w, http.StatusOK, deps.Health.Liveness())
	}
	readinessHandler := func(w http.ResponseWriter, r *http.Request) {
		report := deps.Health.Readiness(r.Context())
		status := http.StatusOK
		if report.Status != "ready" {
			status = http.StatusServiceUnavailable
		}
		writeJSON(w, status, report)
	}

	router.Get("/live", livenessHandler)
	router.Get("/ready", readinessHandler)

	cryptoHandler := NewCryptoHandler(deps.Config, logger)
	cryptoHandler.RegisterRoutes(router)

	for _, registrar := range deps.Registrars {
		registrar.RegisterRoutes(router)
	}

	// If a BasePath is configured (e.g. /v2.0/chatbirrapi/mastercard), also mount
	// all routes under that prefix for seamless gateway / proxy integration.
	basePath := deps.Config.HTTP.NormalizedBasePath()
	if basePath != "" {
		router.Route(basePath, func(sub chi.Router) {
			sub.Get("/live", livenessHandler)
			sub.Get("/ready", readinessHandler)
			cryptoHandler.RegisterRoutes(sub)
			for _, registrar := range deps.Registrars {
				registrar.RegisterRoutes(sub)
			}
		})
	}

	return router
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
