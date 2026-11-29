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

// SingleStore reads cached results only; it cannot execute or enqueue pricing.
type SingleStore interface {
	GetPrice(context.Context, string) (*domain.Result, error)
	GetLatestRun(context.Context, string) (*domain.Result, error)
}

type Single struct{ Store SingleStore }

func (h Single) Get(w http.ResponseWriter, r *http.Request) {
	code, ok := httprequest.Code(w, r, "code")
	if !ok {
		return
	}
	value, err := h.Store.GetPrice(r.Context(), code)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	if value == nil {
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Cached price not found")
		return
	}
	httpresponse.Data(w, view.ResultOf(*value))
}

func (h Single) LatestRun(w http.ResponseWriter, r *http.Request) {
	code, ok := httprequest.Code(w, r, "code")
	if !ok {
		return
	}
	value, err := h.Store.GetLatestRun(r.Context(), code)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	if value == nil {
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Latest pricing run not found")
		return
	}
	httpresponse.Data(w, view.ResultOf(*value))
}
