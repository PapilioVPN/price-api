package httpapi

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	groupservice "github.com/PapilioVPN/price-api/internal/modules/sources/groups/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/sources/groups/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

// Single adapts individual definition requests to the owning service.
type Single struct {
	Service      groupservice.Single
	MaxBodyBytes int64
}

// Create returns the complete definition and its resource location.
func (h Single) Create(w http.ResponseWriter, r *http.Request) {
	var request CreateRequest
	if !httprequest.DecodeJSON(w, r, h.MaxBodyBytes, &request) {
		return
	}
	group, err := h.Service.Create(r.Context(), domain.CreateInput{
		Code: request.Code, Title: request.Title, IsActive: request.IsActive,
	})
	if err != nil {
		respondError(w, r, err)
		return
	}
	w.Header().Set("Location", strings.TrimSuffix(r.URL.Path, "/")+"/"+strconv.FormatInt(group.ID, 10))
	httpresponse.Created(w, groupResponse(group))
}

// GetByID includes inactive definitions and reports a missing record as 404.
func (h Single) GetByID(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	group, err := h.Service.GetByID(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, groupResponse(group))
}

// GetByCode preserves exact codes and decodes escaped path segments once.
func (h Single) GetByCode(w http.ResponseWriter, r *http.Request) {
	code := chi.URLParam(r, "code")
	if r.URL.RawPath != "" {
		var err error
		code, err = url.PathUnescape(code)
		if err != nil {
			httpresponse.Invalid(w, "code", "Invalid group code")
			return
		}
	}
	group, err := h.Service.GetByCode(r.Context(), code)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, groupResponse(group))
}

// Update applies only supplied mutable fields, preserving field presence.
func (h Single) Update(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	var request UpdateRequest
	if !httprequest.DecodeJSON(w, r, h.MaxBodyBytes, &request) {
		return
	}
	group, err := h.Service.Update(r.Context(), id, domain.Changes{
		Title: request.Title, IsActive: request.IsActive,
	})
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, groupResponse(group))
}

// Delete returns the removed group definition.
func (h Single) Delete(w http.ResponseWriter, r *http.Request) {
	id, ok := readID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	group, err := h.Service.Delete(r.Context(), id)
	if err != nil {
		respondError(w, r, err)
		return
	}
	httpresponse.Data(w, groupResponse(group))
}
