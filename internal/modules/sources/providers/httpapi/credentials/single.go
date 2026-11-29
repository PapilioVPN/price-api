package credentials

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/app/services"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// Single adapts single-provider credential reads and replacement separately from profiles.
type Single struct {
	Service      services.Credentials
	MaxBodyBytes int64
}

func (h Single) Get(w http.ResponseWriter, r *http.Request) {
	id, ok := httprequest.ID(w, chi.URLParam(r, "provider_id"))
	if !ok {
		return
	}
	credentials, err := h.Service.Get(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, credentialsResponse(credentials))
}

func (h Single) Set(w http.ResponseWriter, r *http.Request) {
	id, ok := httprequest.ID(w, chi.URLParam(r, "provider_id"))
	if !ok {
		return
	}
	var request Request
	if !httprequest.DecodeJSON(w, r, h.MaxBodyBytes, &request) {
		return
	}
	if !request.Values.IsSpecified() {
		httpresponse.Invalid(w, "values", "Credential values are required")
		return
	}
	values := request.Values.GetOrEmpty()
	credentials, err := h.Service.Set(r.Context(), id, values)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, credentialsResponse(credentials))
}

func (h Single) Clear(w http.ResponseWriter, r *http.Request) {
	id, ok := httprequest.ID(w, chi.URLParam(r, "provider_id"))
	if !ok {
		return
	}
	credentials, err := h.Service.Set(r.Context(), id, nil)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, credentialsResponse(credentials))
}
