// Package httpapi exposes symbol operations through explicit HTTP contracts.
package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// RegisterRoutes registers symbol resources and asset-symbol subresources.
// Each route applies the configured deadline and Core pricing operation permission.
func RegisterRoutes(router chi.Router, single Single, collection Collection, key []byte, scope string, timeout time.Duration) {
	read := auth.Require(key, scope, auth.Read)
	deadline := requestDeadline(timeout)
	router.Route("/admin/symbols", func(r chi.Router) {
		r.Use(deadline)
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
	router.With(deadline, read).Get("/admin/assets/{asset_id}/symbols", collection.GetByAssetID)
	router.With(deadline, read).Get("/admin/assets/batch/symbols", collection.GetByAssetIDs)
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
