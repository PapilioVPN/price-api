package httpapi

import (
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// RegisterRoutes exposes derivation settings without calculating prices. PUT
// requires pricing UPDATE for both initial creation and complete replacement.
func RegisterRoutes(router chi.Router, single Single, collection Collection, key []byte, scope string, timeout time.Duration) {
	private := httpresponse.Private(timeout)
	read := auth.Require(key, scope, auth.Read)
	update := auth.Require(key, scope, auth.Update)
	remove := auth.Require(key, scope, auth.Delete)
	router.With(private, read).Get("/admin/assets/codes/{asset_code}/derivation", single.GetByCode)
	router.With(private, update).Put("/admin/assets/codes/{asset_code}/derivation", single.Save)
	router.With(private, remove).Delete("/admin/assets/codes/{asset_code}/derivation", single.Delete)
	router.With(private, read).Get("/admin/assets/batch/derivations", collection.GetByCodes)
	router.With(private, update).Put("/admin/assets/batch/derivations", collection.SaveMany)
	router.With(private, remove).Delete("/admin/assets/batch/derivations", collection.DeleteMany)
	router.With(private, read).Get("/admin/pricing/derivations", collection.GetAll)
	router.With(private, read).Get("/admin/pricing/derivations/source-assets/codes/{source_asset_code}", single.GetBySourceAssetCode)
	router.With(private, read).Get("/admin/pricing/derivations/source-assets/batch", collection.GetBySourceAssetCodes)
}
