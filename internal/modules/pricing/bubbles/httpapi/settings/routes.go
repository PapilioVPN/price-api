package settings

import (
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// RegisterRoutes exposes reference settings by exact bubble code. PUT requires
// pricing UPDATE for both initial creation and complete replacement.
func RegisterRoutes(router chi.Router, single Single, collection Collection, key []byte, scope string, timeout time.Duration) {
	deadline := httpresponse.Private(timeout)
	read := auth.Require(key, scope, auth.Read)
	router.With(deadline, read).Get("/admin/bubbles/codes/{bubble_code}/pricing-settings", single.GetByCode)
	router.With(deadline, auth.Require(key, scope, auth.Update)).Put("/admin/bubbles/codes/{bubble_code}/pricing-settings", single.Save)
	router.With(deadline, auth.Require(key, scope, auth.Delete)).Delete("/admin/bubbles/codes/{bubble_code}/pricing-settings", single.Delete)
	router.With(deadline, read).Get("/admin/bubbles/batch/pricing-settings", collection.GetByCodes)
	router.With(deadline, read).Get("/admin/pricing/bubble-settings", collection.GetAll)
}
