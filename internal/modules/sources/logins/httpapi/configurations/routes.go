package configurations

import (
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// RegisterRoutes mounts provider-owned configuration; saving never executes remote login.
func RegisterRoutes(router chi.Router, single Single, collection Collection, key []byte, scope string, timeout time.Duration) {
	deadline := httpresponse.Private(timeout)
	router.With(deadline, auth.Require(key, scope, auth.Read)).Get("/admin/providers/{provider_id}/login", single.GetByProviderID)
	router.With(deadline, auth.Require(key, scope, auth.Update)).Put("/admin/providers/{provider_id}/login", single.Save)
	router.With(deadline, auth.Require(key, scope, auth.Delete)).Delete("/admin/providers/{provider_id}/login", single.Delete)
	router.With(deadline, auth.Require(key, scope, auth.Read)).Get("/admin/providers/batch/logins", collection.GetByProviderIDs)
}
