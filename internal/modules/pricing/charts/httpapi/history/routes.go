// Package history exposes line and candle projections of the same stored history.
package history

import (
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/services"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type Handler struct{ Query services.Reads }

func RegisterRoutes(router chi.Router, h Handler, key []byte, scope string, timeout time.Duration) {
	route := router.With(httpresponse.Private(timeout), auth.Require(key, scope, auth.Read))
	route.Get("/admin/assets/{asset_id}/charts/candles", h.AssetCandles)
	route.Get("/admin/assets/{asset_id}/charts/line", h.AssetLine)
	route.Get("/admin/providers/{provider_id}/symbols/{symbol_id}/charts/candles", h.SourceCandles)
	route.Get("/admin/providers/{provider_id}/symbols/{symbol_id}/charts/line", h.SourceLine)
}
