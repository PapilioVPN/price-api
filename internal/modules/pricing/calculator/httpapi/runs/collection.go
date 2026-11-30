package runs

import (
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/services"
	apiresponse "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/httpapi/response"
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
