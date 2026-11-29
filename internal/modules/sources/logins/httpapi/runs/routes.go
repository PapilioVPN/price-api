package runs

import (
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

func RegisterRoutes(router chi.Router, runs Handler, key []byte, scope string, timeout time.Duration) {
	router.With(httpresponse.Private(timeout), auth.Require(key, scope, auth.Create)).Post("/admin/providers/{provider_id}/login/runs", runs.Create)
}
