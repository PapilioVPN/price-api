package configurations

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/services"
	apiresponse "github.com/PapilioVPN/price-api/internal/modules/sources/logins/httpapi/response"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type Single struct {
	Service      services.Single
	MaxBodyBytes int64
}

func (h Single) GetByProviderID(w http.ResponseWriter, r *http.Request) {
	id, ok := httprequest.ID(w, chi.URLParam(r, "provider_id"))
	if !ok {
		return
	}
	login, err := h.Service.GetByProviderID(r.Context(), id)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	httpresponse.Data(w, loginResponse(login))
}

// Save uses the native upsert without a preread. Both first save and replacement return 200.
func (h Single) Save(w http.ResponseWriter, r *http.Request) {
	id, ok := httprequest.ID(w, chi.URLParam(r, "provider_id"))
	if !ok {
		return
	}
	var request SaveRequest
	if !httprequest.DecodeJSON(w, r, h.MaxBodyBytes, &request) {
		return
	}
	input, err := request.configuration()
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	login, err := h.Service.Save(r.Context(), id, input)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	httpresponse.Data(w, loginResponse(login))
}

func (h Single) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := httprequest.ID(w, chi.URLParam(r, "provider_id"))
	if !ok {
		return
	}
	login, err := h.Service.Delete(r.Context(), id)
	if err != nil {
		apiresponse.Error(w, r, err)
		return
	}
	httpresponse.Data(w, loginResponse(login))
}
