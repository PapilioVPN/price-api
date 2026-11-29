// Package httpapi accepts protected manual chart-persistence requests.
package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/app/commands"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	"github.com/PapilioVPN/price-api/internal/platform/auth"
	"github.com/PapilioVPN/price-api/internal/settings"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type Runs struct {
	Command commands.Requests
	Queue   string
}
type RunResponse struct {
	TaskID string `json:"task_id"`
	Queue  string `json:"queue"`
}

func (h Runs) Create(w http.ResponseWriter, r *http.Request) {
	id, err := h.Command.Create(r.Context())
	h.respond(w, r, id, err)
}

func (h Runs) Compact(w http.ResponseWriter, r *http.Request) {
	id, err := h.Command.Compact(r.Context())
	h.respond(w, r, id, err)
}

func (h Runs) respond(w http.ResponseWriter, r *http.Request, id string, err error) {
	if err != nil {
		if errors.Is(r.Context().Err(), context.Canceled) {
			return
		}
		switch {
		case errors.Is(r.Context().Err(), context.DeadlineExceeded):
			httpresponse.Error(w, http.StatusGatewayTimeout, httpresponse.RequestTimeout, "Request timed out")
		case errors.Is(err, domain.ErrAlreadyQueued):
			httpresponse.Error(w, http.StatusConflict, "already_queued", "Chart persistence is already queued or running")
		default:
			httpresponse.Error(w, http.StatusServiceUnavailable, httpresponse.QueueUnavailable, "Chart persistence queue unavailable")
		}
		return
	}
	httpresponse.Accepted(w, RunResponse{TaskID: id, Queue: h.Queue})
}

func RegisterRoutes(router chi.Router, command commands.Requests, cfg settings.ChartsConfig, httpCfg settings.HTTPConfig, authCfg settings.AuthConfig) {
	h := Runs{Command: command, Queue: cfg.Queue}
	router.With(httpresponse.Private(httpCfg.RequestTimeout), auth.Require([]byte(authCfg.Key), authCfg.PricingScope, auth.Create)).Post("/admin/pricing/charts/runs", h.Create)
	router.With(httpresponse.Private(httpCfg.RequestTimeout), auth.Require([]byte(authCfg.Key), authCfg.PricingScope, auth.Create)).Post("/admin/pricing/charts/compactions", h.Compact)
}
