package history

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

func (h Handler) asset(w http.ResponseWriter, r *http.Request) (domain.Chart, time.Time, bool) {
	now := time.Now().UTC()
	id, ok := httprequest.ID(w, chi.URLParam(r, "asset_id"))
	if !ok {
		return domain.Chart{}, now, false
	}
	kind, ok := chartType(w, r)
	if !ok {
		return domain.Chart{}, now, false
	}
	value, err := h.Query.Asset(r.Context(), id, kind, now)
	if err != nil {
		writeError(w, r, err)
		return domain.Chart{}, now, false
	}
	return value, now, true
}
func (h Handler) source(w http.ResponseWriter, r *http.Request) (domain.Chart, time.Time, bool) {
	now := time.Now().UTC()
	provider, ok := httprequest.ID(w, chi.URLParam(r, "provider_id"))
	if !ok {
		return domain.Chart{}, now, false
	}
	symbol, ok := httprequest.ID(w, chi.URLParam(r, "symbol_id"))
	if !ok {
		return domain.Chart{}, now, false
	}
	kind, ok := chartType(w, r)
	if !ok {
		return domain.Chart{}, now, false
	}
	value, err := h.Query.Source(r.Context(), provider, symbol, kind, now)
	if err != nil {
		writeError(w, r, err)
		return domain.Chart{}, now, false
	}
	return value, now, true
}
func (h Handler) AssetCandles(w http.ResponseWriter, r *http.Request) {
	value, now, ok := h.asset(w, r)
	if ok {
		httpresponse.WithMeta(w, candlePoints(value, now.UnixMilli()), metadata(value.Metadata))
	}
}
func (h Handler) AssetLine(w http.ResponseWriter, r *http.Request) {
	value, _, ok := h.asset(w, r)
	if ok {
		httpresponse.WithMeta(w, linePoints(value), metadata(value.Metadata))
	}
}
func (h Handler) SourceCandles(w http.ResponseWriter, r *http.Request) {
	value, now, ok := h.source(w, r)
	if ok {
		httpresponse.WithMeta(w, candlePoints(value, now.UnixMilli()), metadata(value.Metadata))
	}
}
func (h Handler) SourceLine(w http.ResponseWriter, r *http.Request) {
	value, _, ok := h.source(w, r)
	if ok {
		httpresponse.WithMeta(w, linePoints(value), metadata(value.Metadata))
	}
}
