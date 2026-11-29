package httpapi

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/app/services"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// Single adapts individual fetcher requests to the owning service.
type Single struct {
	Service      services.Single
	MaxBodyBytes int64
}

// Create returns the created fetcher and its resource location.
func (h Single) Create(w http.ResponseWriter, r *http.Request) {
	var request CreateRequest
	if !httprequest.DecodeJSON(w, r, h.MaxBodyBytes, &request) {
		return
	}
	input, err := request.input()
	if err != nil {
		respondError(w, r, err)
		return
	}
	fetcher, err := h.Service.Create(r.Context(), input)
	if err != nil {
		respondError(w, r, err)
		return
	}
	w.Header().Set("Location", strings.TrimSuffix(r.URL.Path, "/")+"/"+strconv.FormatInt(fetcher.ID, 10))
	httpresponse.Created(w, fetcherResponse(fetcher))
}

// GetByID reads a required fetcher, including inactive definitions.
func (h Single) GetByID(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	fetcher, err := h.Service.GetByID(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, fetcherResponse(fetcher))
}

// GetByCode decodes once and preserves exact codes, including escaped slashes.
func (h Single) GetByCode(w http.ResponseWriter, r *http.Request) {
	code := chi.URLParam(r, "code")
	if r.URL.RawPath != "" {
		var err error
		code, err = url.PathUnescape(code)
		if err != nil {
			httpresponse.Invalid(w, "code", "Invalid fetcher code")
			return
		}
	}
	fetcher, err := h.Service.GetByCode(r.Context(), code)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, fetcherResponse(fetcher))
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
	changes, err := request.changes()
	if err != nil {
		respondError(w, r, err)
		return
	}
	fetcher, err := h.Service.Update(r.Context(), id, changes)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, fetcherResponse(fetcher))
}

// Delete returns the removed definition without deleting its provider.
func (h Single) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	fetcher, err := h.Service.Delete(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, fetcherResponse(fetcher))
}
