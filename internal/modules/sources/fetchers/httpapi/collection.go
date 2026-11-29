package httpapi

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/domain"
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

// GetActive returns the complete active set, independently of list pagination.
func (h Collection) GetActive(w http.ResponseWriter, r *http.Request) {
	fetchers, err := h.Service.GetActive(r.Context())
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, fetcherResponses(fetchers))
}

// GetByIDs accepts repeated ids parameters and uses a native fetcher set read.
func (h Collection) GetByIDs(w http.ResponseWriter, r *http.Request) {
	ids, ok := readIDs(w, r.URL.Query()["ids"], h.MaxBatchSize)
	if !ok {
		return
	}
	fetchers, err := h.Service.GetByIDs(r.Context(), ids)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, fetcherResponses(fetchers))
}

// GetByCodes accepts repeated exact codes, omitting missing and duplicate keys.
func (h Collection) GetByCodes(w http.ResponseWriter, r *http.Request) {
	codes := r.URL.Query()["codes"]
	if len(codes) == 0 || len(codes) > h.MaxBatchSize {
		httpresponse.Invalid(w, "codes", "Invalid fetcher code set size")
		return
	}
	fetchers, err := h.Service.GetByCodes(r.Context(), codes)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, fetcherResponses(fetchers))
}

// GetByProviderID reads a provider's fetchers, including inactive ones, without pagination.
func (h Collection) GetByProviderID(w http.ResponseWriter, r *http.Request) {
	providerID, ok := readID(w, chi.URLParam(r, "provider_id"))
	if !ok {
		return
	}
	fetchers, err := h.Service.GetByProviderID(r.Context(), providerID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, fetcherResponses(fetchers))
}

// GetByProviderIDs accepts repeated provider ids and uses one native provider-membership set read.
func (h Collection) GetByProviderIDs(w http.ResponseWriter, r *http.Request) {
	providerIDs, ok := readIDs(w, r.URL.Query()["ids"], h.MaxBatchSize)
	if !ok {
		return
	}
	fetchers, err := h.Service.GetByProviderIDs(r.Context(), providerIDs)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, fetcherResponses(fetchers))
}

// List accepts provider_id, q, is_active, page and per_page with explicit page bounds.
func (h Collection) List(w http.ResponseWriter, r *http.Request) {
	pageNumber, perPage, ok := httprequest.ReadPagination(w, r, h.DefaultPerPage, h.MaxPerPage)
	if !ok {
		return
	}
	query := r.URL.Query()
	input := domain.ListInput{Page: pageNumber, PerPage: perPage}
	if query.Has("provider_id") {
		providerID, ok := readID(w, query.Get("provider_id"))
		if !ok {
			return
		}
		input.ProviderID = &providerID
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
	httpresponse.Page(w, fetcherResponses(page.Items), input.Page, input.PerPage, page.Total)
}
