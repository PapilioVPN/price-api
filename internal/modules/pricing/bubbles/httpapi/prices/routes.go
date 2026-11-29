package prices

import (
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

func RegisterRoutes(router chi.Router, single Single, collection Collection, key []byte, scope string, timeout time.Duration) {
	route := router.With(httpresponse.Private(timeout), auth.Require(key, scope, auth.Read))
	route.Get("/admin/bubbles/codes/{code}/price", single.Get)
	route.Get("/admin/bubbles/codes/{code}/pricing/latest-run", single.LatestRun)
	route.Get("/admin/bubbles/batch/prices", collection.Get)
	route.Get("/admin/bubbles/batch/pricing/latest-runs", collection.LatestRuns)
	route.Get("/admin/bubbles/prices", collection.All)
	route.Get("/admin/bubbles/pricing/latest-runs", collection.AllLatestRuns)
}
