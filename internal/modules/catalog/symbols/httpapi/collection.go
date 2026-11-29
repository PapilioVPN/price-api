package httpapi

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// Collection adapts set, membership and page reads with configured request limits.
type Collection struct {
	Service        services.Collection
	DefaultPerPage int
	MaxPerPage     int
	MaxBatchSize   int
}

// GetByIDs accepts repeated ids parameters and uses a native symbol set read.
func (h Collection) GetByIDs(w http.ResponseWriter, r *http.Request) {
	ids, ok := readIDs(w, r.URL.Query()["ids"], h.MaxBatchSize)
	if !ok {
		return
	}
	symbols, err := h.Service.GetByIDs(r.Context(), ids)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, symbolResponses(symbols))
}

// GetByCodes accepts repeated exact codes, omitting missing and duplicate keys.
func (h Collection) GetByCodes(w http.ResponseWriter, r *http.Request) {
	codes := r.URL.Query()["codes"]
	if len(codes) == 0 || len(codes) > h.MaxBatchSize {
		httpresponse.Invalid(w, "codes", "Invalid symbol code set size")
		return
	}
	symbols, err := h.Service.GetByCodes(r.Context(), codes)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, symbolResponses(symbols))
}

// GetByAssetID reads an asset's symbols, including inactive ones, without pagination.
func (h Collection) GetByAssetID(w http.ResponseWriter, r *http.Request) {
	assetID, ok := readID(w, chi.URLParam(r, "asset_id"))
	if !ok {
		return
	}
	symbols, err := h.Service.GetByAssetID(r.Context(), assetID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, symbolResponses(symbols))
}

// GetByAssetIDs accepts repeated asset ids and uses one native asset-membership set read.
func (h Collection) GetByAssetIDs(w http.ResponseWriter, r *http.Request) {
	assetIDs, ok := readIDs(w, r.URL.Query()["ids"], h.MaxBatchSize)
	if !ok {
		return
	}
	symbols, err := h.Service.GetByAssetIDs(r.Context(), assetIDs)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, symbolResponses(symbols))
}

// List accepts asset_id, q, is_active, page and per_page with explicit page bounds.
func (h Collection) List(w http.ResponseWriter, r *http.Request) {
	pageNumber, perPage, ok := httprequest.ReadPagination(w, r, h.DefaultPerPage, h.MaxPerPage)
	if !ok {
		return
	}
	query := r.URL.Query()
	input := domain.ListInput{Page: pageNumber, PerPage: perPage}
	if query.Has("asset_id") {
		assetID, ok := readID(w, query.Get("asset_id"))
		if !ok {
			return
		}
		input.AssetID = &assetID
	}
	if query.Has("q") {
		value := query.Get("q")
		input.Query = &value
	}
	if query.Has("is_active") {
		active, err := strconv.ParseBool(query.Get("is_active"))
		if err != nil {
			httpresponse.Invalid(w, "is_active", "Invalid is_active")
			return
		}
		input.IsActive = &active
	}
	page, err := h.Service.List(r.Context(), input)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Page(w, symbolResponses(page.Items), input.Page, input.PerPage, page.Total)
}
