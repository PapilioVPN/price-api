// Package runs accepts manual derivation requests without reading or calculating prices.
package runs

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/app/commands"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/shared/httprequest"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type Single struct{ Service commands.SingleRuns }
type Collection struct {
	Service      commands.CollectionRuns
	MaxBodyBytes int64
}
type CollectionRequest struct {
	Codes []string `json:"codes"`
}
type Response struct {
	TaskID string `json:"task_id"`
	Queue  string `json:"queue"`
}

func (h Single) Create(w http.ResponseWriter, r *http.Request) {
	code, ok := httprequest.Code(w, r, "asset_code")
	if !ok {
		return
	}
	run, err := h.Service.Create(r.Context(), code)
	if err != nil {
		respondError(w, r, err)
		return
	}
	accepted(w, run)
}
func (h Collection) Create(w http.ResponseWriter, r *http.Request) {
	var input CollectionRequest
	if !httprequest.DecodeJSON(w, r, h.MaxBodyBytes, &input) {
		return
	}
	run, err := h.Service.Create(r.Context(), input.Codes)
	if err != nil {
		respondError(w, r, err)
		return
	}
	accepted(w, run)
}
func (h Collection) CreateActive(w http.ResponseWriter, r *http.Request) {
	run, err := h.Service.CreateActive(r.Context())
	if err != nil {
		respondError(w, r, err)
		return
	}
	accepted(w, run)
}
func accepted(w http.ResponseWriter, run domain.Run) {
	httpresponse.Accepted(w, Response{TaskID: run.ID, Queue: run.Queue})
}
func respondError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(r.Context().Err(), context.Canceled) {
		return
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(r.Context().Err(), context.DeadlineExceeded):
		httpresponse.Error(w, http.StatusGatewayTimeout, httpresponse.RequestTimeout, "Request timed out")
	case errors.Is(err, domain.ErrInvalidInput):
		httpresponse.Invalid(w, "", "Invalid derivation run request")
	case errors.Is(err, domain.ErrQueueUnavailable):
		httpresponse.Error(w, http.StatusServiceUnavailable, httpresponse.QueueUnavailable, "Derivation queue unavailable")
	default:
		httpresponse.Error(w, http.StatusInternalServerError, httpresponse.ServerError, "Internal server error")
	}
}
func RegisterRoutes(router chi.Router, single Single, collection Collection, key []byte, scope string, timeout time.Duration) {
	route := router.With(httpresponse.Private(timeout), auth.Require(key, scope, auth.Create))
	route.Post("/admin/assets/codes/{asset_code}/derivation/runs", single.Create)
	route.Post("/admin/assets/batch/derivations/runs", collection.Create)
	route.Post("/admin/pricing/derivations/runs", collection.CreateActive)
	route.Post("/admin/pricing/derivations/source-assets/codes/{source_asset_code}/runs", collection.CreateBySourceCode)
	route.Post("/admin/pricing/derivations/source-assets/batch/runs", collection.CreateBySourceCodes)
}

func (h Collection) CreateBySourceCode(w http.ResponseWriter, r *http.Request) {
	code, ok := httprequest.Code(w, r, "source_asset_code")
	if !ok {
		return
	}
	run, err := h.Service.CreateBySourceCode(r.Context(), code)
	if err != nil {
		respondError(w, r, err)
		return
	}
	accepted(w, run)
}
func (h Collection) CreateBySourceCodes(w http.ResponseWriter, r *http.Request) {
	var input CollectionRequest
	if !httprequest.DecodeJSON(w, r, h.MaxBodyBytes, &input) {
		return
	}
	run, err := h.Service.CreateBySourceCodes(r.Context(), input.Codes)
	if err != nil {
		respondError(w, r, err)
		return
	}
	accepted(w, run)
}
