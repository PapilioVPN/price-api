package httpapi

import (
	"net/http"
	"strconv"

	bubbleservice "github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// Collection uses independent set and page services with configured HTTP bounds.
type Collection struct {
	Service        bubbleservice.Collection
	DefaultPerPage int
	MaxPerPage     int
	MaxBatchSize   int
}

// GetByIDs accepts repeated ids parameters and performs one native set read.
func (h Collection) GetByIDs(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()["ids"]
	if len(values) == 0 || len(values) > h.MaxBatchSize {
		httpresponse.Invalid(w, "ids", "Invalid bubble ID set size")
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
	bubbles, err := h.Service.GetByIDs(r.Context(), ids)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, bubbleResponses(bubbles))
}

// GetByCodes accepts repeated exact codes and omits missing definitions.
func (h Collection) GetByCodes(w http.ResponseWriter, r *http.Request) {
	codes := r.URL.Query()["codes"]
	if len(codes) == 0 || len(codes) > h.MaxBatchSize {
		httpresponse.Invalid(w, "codes", "Invalid bubble code set size")
		return
	}
	bubbles, err := h.Service.GetByCodes(r.Context(), codes)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, bubbleResponses(bubbles))
}

// List accepts page, per_page, q and is_active with configured pagination bounds.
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
	httpresponse.Page(w, bubbleResponses(page.Items), input.Page, input.PerPage, page.Total)
}
