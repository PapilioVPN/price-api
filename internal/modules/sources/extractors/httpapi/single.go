package httpapi

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/sources/extractors/app/services"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// Single adapts individual extractor requests to the owning service.
type Single struct {
	Service      services.Single
	MaxBodyBytes int64
}

// Create returns the created extractor and its resource location.
func (h Single) Create(w http.ResponseWriter, r *http.Request) {
	var request CreateRequest
	if !httprequest.DecodeJSON(w, r, h.MaxBodyBytes, &request) {
		return
	}
	extractor, err := h.Service.Create(r.Context(), request.input())
	if err != nil {
		respondError(w, r, err)
		return
	}
	w.Header().Set("Location", strings.TrimSuffix(r.URL.Path, "/")+"/"+strconv.FormatInt(extractor.ID, 10))
	httpresponse.Created(w, extractorResponse(extractor))
}

// GetByID reads a required extractor, including inactive definitions.
func (h Single) GetByID(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	extractor, err := h.Service.GetByID(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, extractorResponse(extractor))
}

// GetByCode decodes once and preserves exact codes, including escaped slashes.
func (h Single) GetByCode(w http.ResponseWriter, r *http.Request) {
	code := chi.URLParam(r, "code")
	if r.URL.RawPath != "" {
		var err error
		code, err = url.PathUnescape(code)
		if err != nil {
			httpresponse.Invalid(w, "code", "Invalid extractor code")
			return
		}
	}
	extractor, err := h.Service.GetByCode(r.Context(), code)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, extractorResponse(extractor))
}

// Update sends only supplied mutable fields through the single-record service.
func (h Single) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	var request UpdateRequest
	if !httprequest.DecodeJSON(w, r, h.MaxBodyBytes, &request) {
		return
	}
	extractor, err := h.Service.Update(r.Context(), id, request.changes())
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, extractorResponse(extractor))
}

// Delete returns the removed definition without deleting its fetcher or symbol.
func (h Single) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	extractor, err := h.Service.Delete(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, extractorResponse(extractor))
}
