package definitions

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// Single adapts individual provider requests to the owning service.
type Single struct {
	Service      services.Single
	MaxBodyBytes int64
}

// Create returns the created provider and its resource location.
func (h Single) Create(w http.ResponseWriter, r *http.Request) {
	var request CreateRequest
	if !httprequest.DecodeJSON(w, r, h.MaxBodyBytes, &request) {
		return
	}
	provider, err := h.Service.Create(r.Context(), domain.CreateInput{
		GroupID: request.GroupID, Code: request.Code, Title: request.Title,
		IsActive: request.IsActive, WebsiteURL: request.WebsiteURL, Color: request.Color,
		IconURL: request.IconURL,
	})
	if err != nil {
		respondError(w, r, err)
		return
	}
	w.Header().Set("Location", strings.TrimSuffix(r.URL.Path, "/")+"/"+strconv.FormatInt(provider.ID, 10))
	httpresponse.Created(w, providerResponse(provider))
}

// GetByID reads a required provider, including inactive definitions.
func (h Single) GetByID(w http.ResponseWriter, r *http.Request) {
	id, ok := httprequest.ID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	provider, err := h.Service.GetByID(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, providerResponse(provider))
}

// GetByCode decodes once and preserves exact codes, including escaped slashes.
func (h Single) GetByCode(w http.ResponseWriter, r *http.Request) {
	code := chi.URLParam(r, "code")
	if r.URL.RawPath != "" {
		var err error
		code, err = url.PathUnescape(code)
		if err != nil {
			httpresponse.Invalid(w, "code", "Invalid provider code")
			return
		}
	}
	provider, err := h.Service.GetByCode(r.Context(), code)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, providerResponse(provider))
}

// Update sends only supplied mutable fields through the single-record service.
func (h Single) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := httprequest.ID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	var request UpdateRequest
	if !httprequest.DecodeJSON(w, r, h.MaxBodyBytes, &request) {
		return
	}
	provider, err := h.Service.Update(r.Context(), id, domain.Changes{
		GroupID: request.GroupID, Title: request.Title, IsActive: request.IsActive,
		WebsiteURL: request.WebsiteURL, Color: request.Color, IconURL: request.IconURL,
	})
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, providerResponse(provider))
}

// Delete returns the removed definition without deleting its group.
func (h Single) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := httprequest.ID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	provider, err := h.Service.Delete(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, providerResponse(provider))
}
