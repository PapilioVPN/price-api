package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

func respondError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(r.Context().Err(), context.Canceled) {
		return
	}
	var invalid *domain.ValidationError
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(r.Context().Err(), context.DeadlineExceeded):
		httpresponse.Error(w, http.StatusGatewayTimeout, httpresponse.RequestTimeout, "Request timed out")
	case errors.As(err, &invalid):
		httpresponse.Invalid(w, invalid.Field, "Invalid fetcher field: "+invalid.Field)
	case errors.Is(err, domain.ErrNotFound):
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Fetcher not found")
	case errors.Is(err, domain.ErrProviderNotFound):
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Provider not found")
	case errors.Is(err, domain.ErrCodeConflict):
		httpresponse.Error(w, http.StatusConflict, "fetcher_code_conflict", "Fetcher code already exists")
	default:
		slog.ErrorContext(r.Context(), "fetcher operation failed", "error", err)
		httpresponse.Error(w, http.StatusInternalServerError, httpresponse.ServerError, "Internal server error")
	}
}
