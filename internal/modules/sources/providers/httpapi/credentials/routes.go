package credentials

import (
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

func RegisterRoutes(router chi.Router, single Single, collection Collection, key []byte, scope string, timeout time.Duration) {
	private := httpresponse.Private(timeout)
	router.With(private, auth.Require(key, scope, auth.Read)).Get("/admin/providers/{provider_id}/credentials", single.Get)
	router.With(private, auth.Require(key, scope, auth.Update)).Put("/admin/providers/{provider_id}/credentials", single.Set)
	router.With(private, auth.Require(key, scope, auth.Delete)).Delete("/admin/providers/{provider_id}/credentials", single.Clear)
	router.With(private, auth.Require(key, scope, auth.Read)).Get("/admin/providers/batch/credentials", collection.GetByProviderIDs)
}
