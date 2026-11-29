package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/system/health/app/services"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type Handler struct {
	Service services.Service
	Timeout time.Duration
}

func (h Handler) Public(w http.ResponseWriter, r *http.Request) {
	respond(h.Timeout, h.Service.Check).ServeHTTP(w, r)
}

func (h Handler) Admin() http.Handler {
	router := chi.NewRouter()
	router.Get("/postgres", respond(h.Timeout, h.Service.CheckPostgres))
	router.Get("/redis", respond(h.Timeout, h.Service.CheckRedis))
	router.Get("/postgres/time", respond(h.Timeout, h.Service.ReadTime))
	return router
}

func respond[T any](timeout time.Duration, read func(context.Context) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		value, err := read(ctx)
		if r.Context().Err() != nil {
			return
		}
		if err != nil {
			slog.ErrorContext(r.Context(), "health probe failed", "error", err)
			httpresponse.Error(w, http.StatusInternalServerError, httpresponse.ServerError, "Internal server error")
			return
		}
		httpresponse.Data(w, value)
	}
}
