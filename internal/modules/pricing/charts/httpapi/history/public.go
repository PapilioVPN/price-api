package history

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/services"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// Public exposes only final asset series, resolved by their exact catalog code.
type Public struct{ Query services.Reads }

func (h Public) Candles(w http.ResponseWriter, r *http.Request) {
	code, ok := httprequest.Code(w, r, "code")
	if !ok {
		return
	}
	kind, ok := chartType(w, r)
	if !ok {
		return
	}
	now := time.Now().UTC()
	value, err := h.Query.AssetByCode(r.Context(), code, kind, now)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpresponse.WithMeta(w, candlePoints(value, now.UnixMilli()), metadata(value.Metadata))
}

func (h Public) Line(w http.ResponseWriter, r *http.Request) {
	code, ok := httprequest.Code(w, r, "code")
	if !ok {
		return
	}
	kind, ok := chartType(w, r)
	if !ok {
		return
	}
	value, err := h.Query.AssetByCode(r.Context(), code, kind, time.Now().UTC())
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpresponse.WithMeta(w, linePoints(value), metadata(value.Metadata))
}

func (h Public) Current(w http.ResponseWriter, r *http.Request) {
	code, ok := httprequest.Code(w, r, "code")
	if !ok {
		return
	}
	kind, ok := chartType(w, r)
	if !ok {
		return
	}
	now := time.Now().UTC()
	value, err := h.Query.CurrentAssetByCode(r.Context(), code, kind, now)
	if err != nil {
		writeError(w, r, err)
		return
	}
	points := candlePoints(value, now.UnixMilli())
	if len(points) == 0 {
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Current candle not found")
		return
	}
	httpresponse.WithMeta(w, points[0], metadata(value.Metadata))
}

func RegisterPublicRoutes(router chi.Router, h Public, timeout time.Duration) {
	route := router.With(httpresponse.Private(timeout))
	route.Get("/assets/{code}/charts/candles", h.Candles)
	route.Get("/assets/{code}/charts/line", h.Line)
	route.Get("/assets/{code}/charts/candles/current", h.Current)
}
