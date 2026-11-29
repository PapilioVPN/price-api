package definitions

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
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

// GetByIDs accepts repeated ids parameters and uses a native provider set read.
func (h Collection) GetByIDs(w http.ResponseWriter, r *http.Request) {
	ids, ok := httprequest.IDs(w, r.URL.Query()["ids"], h.MaxBatchSize)
	if !ok {
		return
	}
	providers, err := h.Service.GetByIDs(r.Context(), ids)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, providerResponses(providers))
}

// GetByCodes accepts repeated exact codes, omitting missing and duplicate keys.
func (h Collection) GetByCodes(w http.ResponseWriter, r *http.Request) {
	codes := r.URL.Query()["codes"]
	if len(codes) == 0 || len(codes) > h.MaxBatchSize {
		httpresponse.Invalid(w, "codes", "Invalid provider code set size")
		return
	}
	providers, err := h.Service.GetByCodes(r.Context(), codes)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, providerResponses(providers))
}

// GetByGroupID reads a group's providers, including inactive ones, without pagination.
func (h Collection) GetByGroupID(w http.ResponseWriter, r *http.Request) {
	groupID, ok := httprequest.ID(w, chi.URLParam(r, "group_id"))
	if !ok {
		return
	}
	providers, err := h.Service.GetByGroupID(r.Context(), groupID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, providerResponses(providers))
}

// GetByGroupIDs accepts repeated group ids and uses one native group-membership set read.
func (h Collection) GetByGroupIDs(w http.ResponseWriter, r *http.Request) {
	groupIDs, ok := httprequest.IDs(w, r.URL.Query()["ids"], h.MaxBatchSize)
	if !ok {
		return
	}
	providers, err := h.Service.GetByGroupIDs(r.Context(), groupIDs)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, providerResponses(providers))
}

// List accepts group_id, q, is_active, page and per_page with explicit page bounds.
func (h Collection) List(w http.ResponseWriter, r *http.Request) {
	pageNumber, perPage, ok := httprequest.ReadPagination(w, r, h.DefaultPerPage, h.MaxPerPage)
	if !ok {
		return
	}
	query := r.URL.Query()
	input := domain.ListInput{Page: pageNumber, PerPage: perPage}
	if query.Has("group_id") {
		groupID, ok := httprequest.ID(w, query.Get("group_id"))
		if !ok {
			return
		}
		input.GroupID = &groupID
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
	httpresponse.Page(w, providerResponses(page.Items), input.Page, input.PerPage, page.Total)
}
