package httpapi

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/sources/extractors/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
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

// GetByIDs accepts repeated ids parameters and uses a native extractor set read.
func (h Collection) GetByIDs(w http.ResponseWriter, r *http.Request) {
	ids, ok := readIDs(w, r.URL.Query()["ids"], h.MaxBatchSize)
	if !ok {
		return
	}
	extractors, err := h.Service.GetByIDs(r.Context(), ids)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, extractorResponses(extractors))
}

// GetByCodes accepts repeated exact codes, omitting missing and duplicate keys.
func (h Collection) GetByCodes(w http.ResponseWriter, r *http.Request) {
	codes := r.URL.Query()["codes"]
	if len(codes) == 0 || len(codes) > h.MaxBatchSize {
		httpresponse.Invalid(w, "codes", "Invalid extractor code set size")
		return
	}
	extractors, err := h.Service.GetByCodes(r.Context(), codes)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, extractorResponses(extractors))
}

// GetByFetcherID reads a fetcher's extractors, including inactive ones, without pagination.
func (h Collection) GetByFetcherID(w http.ResponseWriter, r *http.Request) {
	fetcherID, ok := readID(w, chi.URLParam(r, "fetcher_id"))
	if !ok {
		return
	}
	extractors, err := h.Service.GetByFetcherID(r.Context(), fetcherID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, extractorResponses(extractors))
}

// GetByFetcherIDs accepts repeated fetcher ids and uses one native fetcher-membership set read.
func (h Collection) GetByFetcherIDs(w http.ResponseWriter, r *http.Request) {
	fetcherIDs, ok := readIDs(w, r.URL.Query()["ids"], h.MaxBatchSize)
	if !ok {
		return
	}
	extractors, err := h.Service.GetByFetcherIDs(r.Context(), fetcherIDs)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, extractorResponses(extractors))
}

// GetBySymbolID reads a symbol's extractors, including inactive ones, without pagination.
func (h Collection) GetBySymbolID(w http.ResponseWriter, r *http.Request) {
	symbolID, ok := readID(w, chi.URLParam(r, "symbol_id"))
	if !ok {
		return
	}
	extractors, err := h.Service.GetBySymbolID(r.Context(), symbolID)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, extractorResponses(extractors))
}

// GetBySymbolIDs accepts repeated symbol ids and uses one native symbol-membership set read.
func (h Collection) GetBySymbolIDs(w http.ResponseWriter, r *http.Request) {
	symbolIDs, ok := readIDs(w, r.URL.Query()["ids"], h.MaxBatchSize)
	if !ok {
		return
	}
	extractors, err := h.Service.GetBySymbolIDs(r.Context(), symbolIDs)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, extractorResponses(extractors))
}

// List accepts fetcher_id, symbol_id, q, is_active, page and per_page with explicit page bounds.
func (h Collection) List(w http.ResponseWriter, r *http.Request) {
	pageNumber, perPage, ok := httprequest.ReadPagination(w, r, h.DefaultPerPage, h.MaxPerPage)
	if !ok {
		return
	}
	query := r.URL.Query()
	input := domain.ListInput{Page: pageNumber, PerPage: perPage}
	if query.Has("fetcher_id") {
		fetcherID, ok := readID(w, query.Get("fetcher_id"))
		if !ok {
			return
		}
		input.FetcherID = &fetcherID
	}
	if query.Has("symbol_id") {
		symbolID, ok := readID(w, query.Get("symbol_id"))
		if !ok {
			return
		}
		input.SymbolID = &symbolID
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
	httpresponse.Page(w, extractorResponses(page.Items), input.Page, input.PerPage, page.Total)
}
