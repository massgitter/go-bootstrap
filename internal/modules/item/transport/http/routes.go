package http

import "github.com/go-chi/chi/v5"

// RegisterRoutes registers the Item module's public and authenticated HTTP endpoints on the provided chi router.
func (h *Handler) RegisterRoutes(router chi.Router) {
	// Public routes
	router.Get("/items", h.list)
	router.Get("/items/{id}", h.getByID)

	// Authenticated routes
	router.Group(func(r chi.Router) {
		r.Use(h.authenticator.RequireIdentity())

		r.Post("/items", h.create)
		r.Patch("/items/{id}", h.update)
		r.Post("/items/{id}/publish", h.publish)
		r.Post("/items/{id}/archive", h.archive)
		r.Delete("/items/{id}", h.delete)
	})
}
