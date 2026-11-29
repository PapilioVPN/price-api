package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
)

// RegisterRoutes mounts settings resources; committed writes update their schedules.
// Singleton PUT requires pricing UPDATE for both initial creation and replacement.
func RegisterRoutes(router chi.Router, single Single, assets AssetSingle, collection AssetCollection, key []byte, scope string, timeout time.Duration) {
	deadline := requestDeadline(timeout)
	read := auth.Require(key, scope, auth.Read)
	update := auth.Require(key, scope, auth.Update)
	router.With(deadline, read).Get("/admin/pricing/settings", single.Get)
	router.With(deadline, update).Put("/admin/pricing/settings", single.Save)
	router.With(deadline, read).Get("/admin/assets/{asset_id}/pricing-settings", assets.GetByAssetID)
	router.With(deadline, update).Put("/admin/assets/{asset_id}/pricing-settings", assets.Save)
	router.With(deadline, auth.Require(key, scope, auth.Delete)).Delete("/admin/assets/{asset_id}/pricing-settings", assets.Delete)
	router.With(deadline, read).Get("/admin/assets/batch/pricing-settings", collection.GetByAssetIDs)
	router.With(deadline, read).Get("/admin/pricing/asset-settings", collection.GetAll)
	router.With(deadline, read).Get("/admin/pricing/asset-settings/active", collection.GetActive)
}

func requestDeadline(timeout time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			ctx, cancel := context.WithTimeout(r.Context(), timeout)
			defer cancel()
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
