package httpapi

import (
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/app/commands"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/app/services"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type Single struct {
	Service      services.Single
	Changes      commands.Engine
	MaxBodyBytes int64
}

func (h Single) Get(w http.ResponseWriter, r *http.Request) {
	settings, err := h.Service.Get(r.Context())
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, settingsResponse(settings))
}

// Save returns 200 for both initial configuration and full replacement, without a preread.
func (h Single) Save(w http.ResponseWriter, r *http.Request) {
	var request SaveRequest
	if !httprequest.DecodeJSON(w, r, h.MaxBodyBytes, &request) {
		return
	}
	input, err := request.configuration()
	if err != nil {
		respondError(w, r, err)
		return
	}
	settings, err := h.Changes.Save(r.Context(), input)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, settingsResponse(settings))
}
