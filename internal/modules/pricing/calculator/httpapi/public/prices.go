// Package public exposes final cached prices without pricing diagnostics.
package public

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/services"
	apiresponse "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/response"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type Single struct{ Query services.PublicSingle }
type Collection struct{ Query services.PublicCollection }

type Price struct {
	Code  string `json:"code"`
	Price int64  `json:"price"`
}

func (h Single) Get(w http.ResponseWriter, r *http.Request) {
	code, ok := httprequest.Code(w, r, "code")
	if !ok {
		return
	}
	value, err := h.Query.Get(r.Context(), code)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	if value == nil || value.Amounts.Price == nil {
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Cached price not found")
		return
	}
	httpresponse.Data(w, Price{Code: code, Price: *value.Amounts.Price})
}

func (h Collection) All(w http.ResponseWriter, r *http.Request) {
	values, err := h.Query.All(r.Context())
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	prices := make(map[string]int64, len(values))
	for code, value := range values {
		if value.Amounts.Price != nil {
			prices[code] = *value.Amounts.Price
		}
	}
	httpresponse.Data(w, prices)
}

func RegisterRoutes(router chi.Router, single Single, collection Collection, timeout time.Duration) {
	route := router.With(httpresponse.Private(timeout))
	route.Get("/assets/prices", collection.All)
	route.Get("/assets/{code}/price", single.Get)
}
