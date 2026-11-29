package runs

import (
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

func RegisterRoutes(router chi.Router, single Single, collection Collection, key []byte, scope string, timeout time.Duration) {
	create := auth.Require(key, scope, auth.Create)
	deadline := httpresponse.Private(timeout)
	router.With(deadline, create).Post("/admin/bubbles/codes/{bubble_code}/pricing/runs", single.Create)
	router.With(deadline, create).Post("/admin/bubbles/batch/pricing/runs", collection.Create)
	router.With(deadline, create).Post("/admin/pricing/bubbles/runs", collection.CreateActive)
}
