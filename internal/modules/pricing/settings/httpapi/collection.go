package httpapi

import (
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/app/services"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type AssetCollection struct {
	Service      services.AssetCollection
	MaxBatchSize int
}

func (h AssetCollection) GetByAssetIDs(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()["ids"]
	if len(values) == 0 || len(values) > h.MaxBatchSize {
		httpresponse.Invalid(w, "ids", "Invalid asset ID set size")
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
	settings, err := h.Service.GetByAssetIDs(r.Context(), ids)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, assetSettingsResponses(settings))
}

// GetAll returns the complete configuration snapshot, including disabled schedules.
func (h AssetCollection) GetAll(w http.ResponseWriter, r *http.Request) {
	settings, err := h.Service.GetAll(r.Context())
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, assetSettingsResponses(settings))
}

func (h AssetCollection) GetActive(w http.ResponseWriter, r *http.Request) {
	settings, err := h.Service.GetActive(r.Context())
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, assetSettingsResponses(settings))
}
