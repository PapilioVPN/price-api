package settings

import (
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/services"
	apiresponse "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/httpapi/response"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type Collection struct {
	Service      services.Collection
	MaxBatchSize int
}

func (h Collection) GetByCodes(w http.ResponseWriter, r *http.Request) {
	codes := r.URL.Query()["codes"]
	if len(codes) == 0 || len(codes) > h.MaxBatchSize {
		httpresponse.Invalid(w, "codes", "Invalid bubble code set size")
		return
	}
	values, err := h.Service.GetByCodes(r.Context(), codes)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	httpresponse.Data(w, responses(values))
}

func (h Collection) GetAll(w http.ResponseWriter, r *http.Request) {
	values, err := h.Service.GetAll(r.Context())
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	httpresponse.Data(w, responses(values))
}
