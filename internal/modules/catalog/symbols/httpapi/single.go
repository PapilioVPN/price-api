package httpapi

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// Single adapts individual symbol requests to the owning service.
type Single struct {
	Service      services.Single
	MaxBodyBytes int64
}

// Create returns the created symbol and its resource location.
func (h Single) Create(w http.ResponseWriter, r *http.Request) {
	var request CreateRequest
	if !httprequest.DecodeJSON(w, r, h.MaxBodyBytes, &request) {
		return
	}
	symbol, err := h.Service.Create(r.Context(), domain.CreateInput{
		AssetID: request.AssetID, Code: request.Code, Title: request.Title, Currency: request.Currency,
		IsActive: request.IsActive, Description: request.Description, Color: request.Color,
		IconURL: request.IconURL, Priority: request.Priority,
	})
	if err != nil {
		respondError(w, r, err)
		return
	}
	w.Header().Set("Location", strings.TrimSuffix(r.URL.Path, "/")+"/"+strconv.FormatInt(symbol.ID, 10))
	httpresponse.Created(w, symbolResponse(symbol))
}

// GetByID reads a required symbol, including inactive definitions.
func (h Single) GetByID(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	symbol, err := h.Service.GetByID(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, symbolResponse(symbol))
}

// GetByCode decodes once and preserves exact codes, including escaped slashes.
func (h Single) GetByCode(w http.ResponseWriter, r *http.Request) {
	code := chi.URLParam(r, "code")
	if r.URL.RawPath != "" {
		var err error
		code, err = url.PathUnescape(code)
		if err != nil {
			httpresponse.Invalid(w, "code", "Invalid symbol code")
			return
		}
	}
	symbol, err := h.Service.GetByCode(r.Context(), code)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, symbolResponse(symbol))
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
	symbol, err := h.Service.Update(r.Context(), id, domain.Changes{
		Title: request.Title, Currency: request.Currency, IsActive: request.IsActive,
		Description: request.Description, Color: request.Color, IconURL: request.IconURL, Priority: request.Priority,
	})
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, symbolResponse(symbol))
}

// Delete returns the removed definition without deleting its asset.
func (h Single) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	symbol, err := h.Service.Delete(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, symbolResponse(symbol))
}
