package httpapi

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/app/services"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type Single struct {
	Service      services.Single
	MaxBodyBytes int64
}

func (h Single) GetBySymbolID(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, chi.URLParam(r, "symbol_id"))
	if !ok {
		return
	}
	value, err := h.Service.GetBySymbolID(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, response(value))
}

func (h Single) Save(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, chi.URLParam(r, "symbol_id"))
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
	value, err := h.Service.Save(r.Context(), id, input)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, response(value))
}

func (h Single) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, chi.URLParam(r, "symbol_id"))
	if !ok {
		return
	}
	value, err := h.Service.Delete(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, response(value))
}

func readID(w http.ResponseWriter, text string) (int64, bool) {
	id, err := strconv.ParseInt(text, 10, 64)
	if err != nil || id <= 0 {
		httpresponse.Invalid(w, "id", "Invalid symbol ID")
		return 0, false
	}
	return id, true
}
