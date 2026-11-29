package observations

import (
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

func RegisterRoutes(router chi.Router, single Single, collection Collection, key []byte, scope string, timeout time.Duration) {
	route := router.With(httpresponse.Private(timeout), auth.Require(key, scope, auth.Read))
	route.Get("/admin/symbols/codes/{code}/quotes", single.Quotes)
	route.Get("/admin/symbols/batch/quotes", collection.Quotes)
	route.Get("/admin/symbols/quotes", collection.AllQuotes)
	route.Get("/admin/fetchers/codes/{code}/state", single.FetcherState)
	route.Get("/admin/fetchers/batch/states", collection.FetcherState)
	route.Get("/admin/fetchers/states", collection.AllFetcherState)
	route.Get("/admin/extractors/codes/{code}/state", single.ExtractorState)
	route.Get("/admin/extractors/batch/states", collection.ExtractorState)
	route.Get("/admin/extractors/states", collection.AllExtractorState)
}
