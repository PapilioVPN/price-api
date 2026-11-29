package httpapi

import (
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/app/services"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type Collection struct {
	Service      services.Collection
	MaxBatchSize int
}

func (h Collection) GetBySymbolIDs(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()["ids"]
	if len(values) == 0 || len(values) > h.MaxBatchSize {
		httpresponse.Invalid(w, "ids", "Invalid symbol ID set size")
		return
	}
	ids := make([]int64, len(values))
	for i, value := range values {
		id, ok := readID(w, value)
		if !ok {
			return
		}
		ids[i] = id
	}
	settings, err := h.Service.GetBySymbolIDs(r.Context(), ids)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, responses(settings))
}

func (h Collection) GetAll(w http.ResponseWriter, r *http.Request) {
	settings, err := h.Service.GetAll(r.Context())
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, responses(settings))
}
