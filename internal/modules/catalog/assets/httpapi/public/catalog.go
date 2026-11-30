// Package public exposes display-only catalog entries.
package public

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/app/services"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

type Entry struct {
	Title   string  `json:"title"`
	Code    string  `json:"code"`
	Color   *string `json:"color"`
	IconURL *string `json:"icon_url"`
}

type Handler struct {
	Query services.Catalog
}

func (h Handler) All(w http.ResponseWriter, r *http.Request) {
	value, err := h.Query.All(r.Context())
	if err != nil {
		switch {
		case errors.Is(r.Context().Err(), context.Canceled):
		case errors.Is(err, context.DeadlineExceeded):
			httpresponse.Error(w, http.StatusGatewayTimeout, httpresponse.RequestTimeout, "Request timed out")
		default:
			slog.ErrorContext(r.Context(), "public asset catalog read failed")
			httpresponse.Error(w, http.StatusInternalServerError, httpresponse.ServerError, "Internal server error")
		}
		return
	}
	items := make([]Entry, 0, len(value))
	for _, v := range value {
		items = append(items, Entry{Title: v.Title, Code: v.Code, Color: v.Color, IconURL: v.IconURL})
	}
	httpresponse.Data(w, items)
}

func RegisterRoutes(router chi.Router, handler Handler, timeout time.Duration) {
	router.With(httpresponse.Private(timeout)).Get("/assets", handler.All)
}
