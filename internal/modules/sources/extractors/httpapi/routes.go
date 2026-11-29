// Package httpapi exposes extractor operations through explicit HTTP contracts.
package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// RegisterRoutes registers extractor resources and fetcher-extractor subresources.
// Each route applies the configured deadline and Core pricing operation permission.
func RegisterRoutes(router chi.Router, single Single, collection Collection, key []byte, scope string, timeout time.Duration) {
	read := auth.Require(key, scope, auth.Read)
	deadline := requestDeadline(timeout)
	private := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			next.ServeHTTP(w, r)
		})
	}
	router.Route("/admin/extractors", func(r chi.Router) {
		r.Use(private, deadline)
		r.NotFound(func(w http.ResponseWriter, r *http.Request) {
			httpresponse.Error(w, http.StatusNotFound, httpresponse.RouteNotFound, "Not found")
		})
		r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
			httpresponse.Error(w, http.StatusMethodNotAllowed, httpresponse.MethodNotAllowed, "Method not allowed")
		})
		r.With(read).Get("/", collection.List)
		r.With(read).Get("/batch", collection.GetByIDs)
		r.With(read).Get("/codes", collection.GetByCodes)
		r.With(read).Get("/codes/{code}", single.GetByCode)
		r.With(read).Get("/{id}", single.GetByID)
		r.With(auth.Require(key, scope, auth.Create)).Post("/", single.Create)
		r.With(auth.Require(key, scope, auth.Update)).Patch("/{id}", single.Update)
		r.With(auth.Require(key, scope, auth.Delete)).Delete("/{id}", single.Delete)
	})
	router.With(private, deadline, read).Get("/admin/fetchers/{fetcher_id}/extractors", collection.GetByFetcherID)
	router.With(private, deadline, read).Get("/admin/fetchers/batch/extractors", collection.GetByFetcherIDs)
	router.With(private, deadline, read).Get("/admin/symbols/{symbol_id}/extractors", collection.GetBySymbolID)
	router.With(private, deadline, read).Get("/admin/symbols/batch/extractors", collection.GetBySymbolIDs)
}

func requestDeadline(timeout time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), timeout)
			defer cancel()
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
