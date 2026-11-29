package httpapi

import (
	"net/http"
	"strconv"

	assetservice "github.com/PapilioVPN/price-api/internal/modules/catalog/assets/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// Collection uses the independent set/page service with configured request limits.
type Collection struct {
	Service        assetservice.Collection
	DefaultPerPage int
	MaxPerPage     int
	MaxBatchSize   int
}

// GetByIDs accepts repeated ids parameters and executes one native set read.
func (h Collection) GetByIDs(w http.ResponseWriter, r *http.Request) {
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
	assets, err := h.Service.GetByIDs(r.Context(), ids)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, assetResponses(assets))
}

// GetByCodes accepts repeated codes parameters; missing codes are omitted.
func (h Collection) GetByCodes(w http.ResponseWriter, r *http.Request) {
	codes := r.URL.Query()["codes"]
	if len(codes) == 0 || len(codes) > h.MaxBatchSize {
		httpresponse.Invalid(w, "codes", "Invalid asset code set size")
		return
	}
	assets, err := h.Service.GetByCodes(r.Context(), codes)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, assetResponses(assets))
}

// List accepts page, per_page, q and is_active filters and retains the filtered total.
func (h Collection) List(w http.ResponseWriter, r *http.Request) {
	pageNumber, perPage, ok := httprequest.ReadPagination(w, r, h.DefaultPerPage, h.MaxPerPage)
	if !ok {
		return
	}
	query := r.URL.Query()
	input := domain.ListInput{Page: pageNumber, PerPage: perPage}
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
	httpresponse.Page(w, assetResponses(page.Items), input.Page, input.PerPage, page.Total)
}
