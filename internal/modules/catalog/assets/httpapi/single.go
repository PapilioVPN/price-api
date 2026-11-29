package httpapi

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	assetservice "github.com/PapilioVPN/price-api/internal/modules/catalog/assets/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// Single adapts individual asset requests to the owning single-record service.
type Single struct {
	Service      assetservice.Single
	MaxBodyBytes int64
}

// Create returns the created representation and its resource location.
func (h Single) Create(w http.ResponseWriter, r *http.Request) {
	var request CreateRequest
	if !httprequest.DecodeJSON(w, r, h.MaxBodyBytes, &request) {
		return
	}
	asset, err := h.Service.Create(r.Context(), domain.CreateInput{
		Code: request.Code, Title: request.Title, IsActive: request.IsActive,
		IsHidden: request.IsHidden,
		Color:    request.Color, IconURL: request.IconURL, Priority: request.Priority,
	})
	if err != nil {
		respondError(w, r, err)
		return
	}
	w.Header().Set("Location", strings.TrimSuffix(r.URL.Path, "/")+"/"+strconv.FormatInt(asset.ID, 10))
	httpresponse.Created(w, assetResponse(asset))
}

// GetByID reads a required individual asset, including inactive records.
func (h Single) GetByID(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	asset, err := h.Service.GetByID(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, assetResponse(asset))
}

// GetByCode preserves exact codes, including percent signs and escaped slashes.
func (h Single) GetByCode(w http.ResponseWriter, r *http.Request) {
	code := chi.URLParam(r, "code")
	if r.URL.RawPath != "" {
		var err error
		code, err = url.PathUnescape(code)
		if err != nil {
			httpresponse.Invalid(w, "code", "Invalid asset code")
			return
		}
	}
	asset, err := h.Service.GetByCode(r.Context(), code)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, assetResponse(asset))
}

// Update applies only supplied mutable fields through the single-record service.
func (h Single) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	var request UpdateRequest
	if !httprequest.DecodeJSON(w, r, h.MaxBodyBytes, &request) {
		return
	}
	asset, err := h.Service.Update(r.Context(), id, domain.Changes{
		Title: request.Title, IsActive: request.IsActive, Color: request.Color,
		IsHidden: request.IsHidden,
		IconURL:  request.IconURL, Priority: request.Priority,
	})
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, assetResponse(asset))
}

// Delete returns the removed record through the single-record service.
func (h Single) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	asset, err := h.Service.Delete(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, assetResponse(asset))
}
