package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/app/commands"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/app/services"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type AssetSingle struct {
	Service      services.AssetSingle
	Changes      commands.Asset
	MaxBodyBytes int64
	MaxGroups    int
}

func (h AssetSingle) GetByAssetID(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, chi.URLParam(r, "asset_id"))
	if !ok {
		return
	}
	settings, err := h.Service.GetByAssetID(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, assetSettingsResponse(settings))
}

func (h AssetSingle) Save(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, chi.URLParam(r, "asset_id"))
	if !ok {
		return
	}
	var request AssetSaveRequest
	if !httprequest.DecodeJSON(w, r, h.MaxBodyBytes, &request) {
		return
	}
	input, err := request.configuration(h.MaxGroups)
	if err != nil {
		respondError(w, r, err)
		return
	}
	settings, err := h.Changes.Save(r.Context(), id, input)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, assetSettingsResponse(settings))
}

func (h AssetSingle) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, chi.URLParam(r, "asset_id"))
	if !ok {
		return
	}
	settings, err := h.Changes.Delete(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, assetSettingsResponse(settings))
}
