package prices

import (
	"context"
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	view "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/prices/representation"
	apiresponse "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/response"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type CollectionStore interface {
	GetPrices(context.Context, []string) (map[string]domain.Result, error)
	GetLatestRuns(context.Context, []string) (map[string]domain.Result, error)
	GetAllPrices(context.Context) (map[string]domain.Result, error)
	GetAllLatestRuns(context.Context) (map[string]domain.Result, error)
}

type Collection struct {
	Store        CollectionStore
	MaxBatchSize int
}

func (h Collection) Get(w http.ResponseWriter, r *http.Request) {
	codes, ok := httprequest.Codes(w, r, h.MaxBatchSize)
	if !ok {
		return
	}
	values, err := h.Store.GetPrices(r.Context(), codes)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	httpresponse.Data(w, priceResponses(values))
}

func (h Collection) LatestRuns(w http.ResponseWriter, r *http.Request) {
	codes, ok := httprequest.Codes(w, r, h.MaxBatchSize)
	if !ok {
		return
	}
	values, err := h.Store.GetLatestRuns(r.Context(), codes)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	httpresponse.Data(w, priceResponses(values))
}

func (h Collection) All(w http.ResponseWriter, r *http.Request) {
	values, err := h.Store.GetAllPrices(r.Context())
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	httpresponse.Data(w, priceResponses(values))
}

func (h Collection) AllLatestRuns(w http.ResponseWriter, r *http.Request) {
	values, err := h.Store.GetAllLatestRuns(r.Context())
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	httpresponse.Data(w, priceResponses(values))
}

func priceResponses(values map[string]domain.Result) map[string]view.Result {
	result := make(map[string]view.Result, len(values))
	for code, v := range values {
		result[code] = view.ResultOf(v)
	}
	return result
}
