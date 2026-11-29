// Package httpapi exposes catalog asset operations through explicit HTTP contracts.
// Single and Collection call their corresponding services independently.
package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// Routes applies Core's per-operation permissions and a configured request deadline.
// It uses the existing HTTP server; it does not own database or cache clients.
func Routes(single Single, collection Collection, key []byte, scope string, timeout time.Duration) http.Handler {
	router := chi.NewRouter()
	router.NotFound(func(w http.ResponseWriter, r *http.Request) {
		httpresponse.Error(w, http.StatusNotFound, httpresponse.RouteNotFound, "Not found")
	})
	router.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		httpresponse.Error(w, http.StatusMethodNotAllowed, httpresponse.MethodNotAllowed, "Method not allowed")
	})
	read := auth.Require(key, scope, auth.Read)
	router.With(read).Get("/", collection.List)
	router.With(read).Get("/batch", collection.GetByIDs)
	router.With(read).Get("/codes", collection.GetByCodes)
	router.With(read).Get("/codes/{code}", single.GetByCode)
	router.With(read).Get("/{id}", single.GetByID)
	router.With(auth.Require(key, scope, auth.Create)).Post("/", single.Create)
	router.With(auth.Require(key, scope, auth.Update)).Patch("/{id}", single.Update)
	router.With(auth.Require(key, scope, auth.Delete)).Delete("/{id}", single.Delete)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		router.ServeHTTP(w, r.WithContext(ctx))
	})
}
