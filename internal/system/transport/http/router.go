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

	router.Use(appmiddleware.RequestID)
	router.Use(appmiddleware.Recovery(deps.Logger))
	router.Use(appmiddleware.Logging(deps.Logger))
	router.Use(appmiddleware.SecurityHeaders)
	router.Use(appmiddleware.CORS(deps.Config.HTTP.AllowedOrigins))
	router.Use(appmiddleware.MaxBytesBody(deps.Config.HTTP.MaxRequestBodyBytes))
	if deps.Config.HTTP.RateLimitPerMinute > 0 && deps.RateLimitStore != nil {
		router.Use(appmiddleware.RateLimit(deps.Config.HTTP.RateLimitPerMinute, deps.RateLimitStore))
	}

	router.Get("/live", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, deps.Health.Liveness())
	})
	router.Get("/ready", func(w http.ResponseWriter, r *http.Request) {
		report := deps.Health.Readiness(r.Context())
		status := http.StatusOK
		if report.Status != "ready" {
			status = http.StatusServiceUnavailable
		}
		writeJSON(w, status, report)
	})

	var mount chi.Router = router
	if deps.Config.HTTP.BasePath != "" {
		router.Route(deps.Config.HTTP.BasePath, func(r chi.Router) {
			mount = r
			for _, registrar := range deps.Registrars {
				registrar.RegisterRoutes(mount)
			}
		})
		return router
	}

	for _, registrar := range deps.Registrars {
		registrar.RegisterRoutes(mount)
	}
	return router
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
