package httpapi

import (
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/app/services"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type Single struct {
	Service      services.Single
	MaxBodyBytes int64
}

func (h Single) GetByCode(w http.ResponseWriter, r *http.Request) {
	code, ok := httprequest.Code(w, r, "asset_code")
	if !ok {
		return
	}
	value, err := h.Service.GetByCode(r.Context(), code)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, response(value))
}

func (h Single) Save(w http.ResponseWriter, r *http.Request) {
	code, ok := httprequest.Code(w, r, "asset_code")
	if !ok {
		return
	}
	var request SaveRequest
	if !httprequest.DecodeJSON(w, r, h.MaxBodyBytes, &request) {
		return
	}
	input, err := request.configuration()
	if err != nil {
		respondError(w, r, err)
		return
	}
	value, err := h.Service.Save(r.Context(), code, input)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, response(value))
}

func (h Single) Delete(w http.ResponseWriter, r *http.Request) {
	code, ok := httprequest.Code(w, r, "asset_code")
	if !ok {
		return
	}
	value, err := h.Service.Delete(r.Context(), code)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, response(value))
}

func (h Single) GetBySourceAssetCode(w http.ResponseWriter, r *http.Request) {
	code, ok := httprequest.Code(w, r, "source_asset_code")
	if !ok {
		return
	}
	values, err := h.Service.GetBySourceAssetCode(r.Context(), code)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, responses(values))
}
