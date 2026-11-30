package runs

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/services"
	apiresponse "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/httpapi/response"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
)

type Collection struct {
	Service      services.CollectionRuns
	MaxBodyBytes int64
}

func (h Collection) Create(w http.ResponseWriter, r *http.Request) {
	var input CollectionRequest
	if !httprequest.DecodeJSON(w, r, h.MaxBodyBytes, &input) {
		return
	}
	run, err := h.Service.Create(r.Context(), input.IDs)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	accepted(w, run)
}
func (h Collection) CreateActive(w http.ResponseWriter, r *http.Request) {
	run, err := h.Service.CreateActive(r.Context())
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	accepted(w, run)
}
func (h Collection) CreateByProviderID(w http.ResponseWriter, r *http.Request) {
	id, ok := httprequest.ID(w, chi.URLParam(r, "provider_id"))
	if !ok {
		return
	}
	run, err := h.Service.CreateByProviderID(r.Context(), id)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	accepted(w, run)
}
