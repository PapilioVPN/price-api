package observations

import (
	"context"
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	view "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/httpapi/observations/representation"
	apiresponse "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/httpapi/response"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type SingleStore interface {
	GetQuotesBySymbolCode(context.Context, string) ([]domain.Quote, error)
	GetFetcherState(context.Context, string) (*domain.FetcherState, error)
	GetExtractorState(context.Context, string) (*domain.ExtractorState, error)
}

type Single struct{ Store SingleStore }

func (h Single) Quotes(w http.ResponseWriter, r *http.Request) {
	code, ok := httprequest.Code(w, r, "code")
	if !ok {
		return
	}
	value, err := h.Store.GetQuotesBySymbolCode(r.Context(), code)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	if len(value) == 0 {
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Cached observation not found")
		return
	}
	httpresponse.Data(w, quoteResponses(value))
}

func (h Single) FetcherState(w http.ResponseWriter, r *http.Request) {
	code, ok := httprequest.Code(w, r, "code")
	if !ok {
		return
	}
	value, err := h.Store.GetFetcherState(r.Context(), code)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	if value == nil {
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Cached observation not found")
		return
	}
	httpresponse.Data(w, view.FetcherStateOf(*value))
}

func (h Single) ExtractorState(w http.ResponseWriter, r *http.Request) {
	code, ok := httprequest.Code(w, r, "code")
	if !ok {
		return
	}
	value, err := h.Store.GetExtractorState(r.Context(), code)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	if value == nil {
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Cached observation not found")
		return
	}
	httpresponse.Data(w, view.ExtractorStateOf(*value))
}
