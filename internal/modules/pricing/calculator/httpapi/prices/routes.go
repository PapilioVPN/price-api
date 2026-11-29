package prices

import (
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

func RegisterRoutes(router chi.Router, single Single, collection Collection, key []byte, scope string, timeout time.Duration) {
	route := router.With(httpresponse.Private(timeout), auth.Require(key, scope, auth.Read))
	route.Get("/admin/assets/codes/{code}/price", single.Get)
	route.Get("/admin/assets/codes/{code}/pricing/latest-run", single.LatestRun)
	route.Get("/admin/assets/batch/prices", collection.Get)
	route.Get("/admin/assets/batch/pricing/latest-runs", collection.LatestRuns)
	route.Get("/admin/assets/prices", collection.All)
	route.Get("/admin/assets/pricing/latest-runs", collection.AllLatestRuns)
}
