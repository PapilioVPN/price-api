package runs

import (
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

func RegisterRoutes(router chi.Router, single Single, collection Collection, key []byte, scope string, timeout time.Duration) {
	private := httpresponse.Private(timeout)
	create := auth.Require(key, scope, auth.Create)
	router.With(private, create).Post("/admin/assets/{asset_id}/pricing/runs", single.Create)
	router.With(private, create).Post("/admin/assets/batch/pricing/runs", collection.Create)
	router.With(private, create).Post("/admin/pricing/calculator/runs", collection.CreateActive)
}
