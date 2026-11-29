package httpapi

import (
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/app/services"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type Collection struct {
	Service      services.Collection
	MaxBatchSize int
	MaxBodyBytes int64
}

func (h Collection) GetByCodes(w http.ResponseWriter, r *http.Request) {
	codes, ok := httprequest.Codes(w, r, h.MaxBatchSize)
	if !ok {
		return
	}
	values, err := h.Service.GetByCodes(r.Context(), codes)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, responses(values))
}

func (h Collection) SaveMany(w http.ResponseWriter, r *http.Request) {
	var request SaveManyRequest
	if !httprequest.DecodeJSON(w, r, h.MaxBodyBytes, &request) {
		return
	}
	inputs, err := request.configurations(h.MaxBatchSize)
	if err != nil {
		respondError(w, r, err)
		return
	}
	values, err := h.Service.SaveMany(r.Context(), inputs)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, responses(values))
}

func (h Collection) DeleteMany(w http.ResponseWriter, r *http.Request) {
	codes, ok := httprequest.Codes(w, r, h.MaxBatchSize)
	if !ok {
		return
	}
	values, err := h.Service.DeleteMany(r.Context(), codes)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, responses(values))
}

func (h Collection) GetBySourceAssetCodes(w http.ResponseWriter, r *http.Request) {
	codes, ok := httprequest.Codes(w, r, h.MaxBatchSize)
	if !ok {
		return
	}
	values, err := h.Service.GetBySourceAssetCodes(r.Context(), codes)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, responses(values))
}

func (h Collection) GetAll(w http.ResponseWriter, r *http.Request) {
	values, err := h.Service.GetAll(r.Context())
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, responses(values))
}
