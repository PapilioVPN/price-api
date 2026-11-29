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

type CollectionStore interface {
	GetQuotesBySymbolCodes(context.Context, []string) (map[string][]domain.Quote, error)
	GetFetcherStates(context.Context, []string) (map[string]domain.FetcherState, error)
	GetExtractorStates(context.Context, []string) (map[string]domain.ExtractorState, error)
	GetAllQuotes(context.Context) (map[string][]domain.Quote, error)
	GetAllFetcherStates(context.Context) (map[string]domain.FetcherState, error)
	GetAllExtractorStates(context.Context) (map[string]domain.ExtractorState, error)
}

type Collection struct {
	Store        CollectionStore
	MaxBatchSize int
}

func quoteResponses(values []domain.Quote) []view.Quote {
	result := make([]view.Quote, len(values))
	for i, v := range values {
		result[i] = view.QuoteOf(v)
	}
	return result
}

func (h Collection) Quotes(w http.ResponseWriter, r *http.Request) {
	codes, ok := httprequest.Codes(w, r, h.MaxBatchSize)
	if !ok {
		return
	}
	values, err := h.Store.GetQuotesBySymbolCodes(r.Context(), codes)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	result := make(map[string][]view.Quote, len(values))
	for code, value := range values {
		result[code] = quoteResponses(value)
	}
	httpresponse.Data(w, result)
}

func (h Collection) AllQuotes(w http.ResponseWriter, r *http.Request) {
	values, err := h.Store.GetAllQuotes(r.Context())
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	result := make(map[string][]view.Quote, len(values))
	for code, value := range values {
		result[code] = quoteResponses(value)
	}
	httpresponse.Data(w, result)
}

func (h Collection) FetcherState(w http.ResponseWriter, r *http.Request) {
	codes, ok := httprequest.Codes(w, r, h.MaxBatchSize)
	if !ok {
		return
	}
	values, err := h.Store.GetFetcherStates(r.Context(), codes)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	result := make(map[string]view.FetcherState, len(values))
	for code, value := range values {
		result[code] = view.FetcherStateOf(value)
	}
	httpresponse.Data(w, result)
}

func (h Collection) AllFetcherState(w http.ResponseWriter, r *http.Request) {
	values, err := h.Store.GetAllFetcherStates(r.Context())
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	result := make(map[string]view.FetcherState, len(values))
	for code, value := range values {
		result[code] = view.FetcherStateOf(value)
	}
	httpresponse.Data(w, result)
}

func (h Collection) ExtractorState(w http.ResponseWriter, r *http.Request) {
	codes, ok := httprequest.Codes(w, r, h.MaxBatchSize)
	if !ok {
		return
	}
	values, err := h.Store.GetExtractorStates(r.Context(), codes)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	result := make(map[string]view.ExtractorState, len(values))
	for code, value := range values {
		result[code] = view.ExtractorStateOf(value)
	}
	httpresponse.Data(w, result)
}

func (h Collection) AllExtractorState(w http.ResponseWriter, r *http.Request) {
	values, err := h.Store.GetAllExtractorStates(r.Context())
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	result := make(map[string]view.ExtractorState, len(values))
	for code, value := range values {
		result[code] = view.ExtractorStateOf(value)
	}
	httpresponse.Data(w, result)
}
