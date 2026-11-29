package settings

import (
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/services"
	apiresponse "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/httpapi/response"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type Single struct {
	Service      services.Single
	MaxBodyBytes int64
	MaxBatchSize int
}

func (h Single) GetByCode(w http.ResponseWriter, r *http.Request) {
	code, ok := readCode(w, r)
	if !ok {
		return
	}
	value, err := h.Service.GetByCode(r.Context(), code)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	httpresponse.Data(w, apiresponse.SettingsOf(value))
}

func (h Single) Save(w http.ResponseWriter, r *http.Request) {
	code, ok := readCode(w, r)
	if !ok {
		return
	}
	var request SaveRequest
	if !httprequest.DecodeJSON(w, r, h.MaxBodyBytes, &request) {
		return
	}
	input, err := request.configuration(h.MaxBatchSize)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	value, err := h.Service.Save(r.Context(), code, input)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	httpresponse.Data(w, apiresponse.SettingsOf(value))
}

func (h Single) Delete(w http.ResponseWriter, r *http.Request) {
	code, ok := readCode(w, r)
	if !ok {
		return
	}
	value, err := h.Service.Delete(r.Context(), code)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	httpresponse.Data(w, apiresponse.SettingsOf(value))
}
