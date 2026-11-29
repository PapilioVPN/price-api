package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

// RegisterRoutes owns per-symbol conversion resources. PUT requires pricing UPDATE
// both for the first definition and for complete replacement; it executes no pricing.
func RegisterRoutes(router chi.Router, single Single, collection Collection, key []byte, scope string, timeout time.Duration) {
	deadline := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			ctx, cancel := context.WithTimeout(r.Context(), timeout)
			defer cancel()
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	read := auth.Require(key, scope, auth.Read)
	router.With(deadline, read).Get("/admin/symbols/{symbol_id}/conversion", single.GetBySymbolID)
	router.With(deadline, auth.Require(key, scope, auth.Update)).Put("/admin/symbols/{symbol_id}/conversion", single.Save)
	router.With(deadline, auth.Require(key, scope, auth.Delete)).Delete("/admin/symbols/{symbol_id}/conversion", single.Delete)
	router.With(deadline, read).Get("/admin/symbols/batch/conversions", collection.GetBySymbolIDs)
	router.With(deadline, read).Get("/admin/pricing/conversions", collection.GetAll)
}
