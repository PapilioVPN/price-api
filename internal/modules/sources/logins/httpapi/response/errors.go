package response

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

func Error(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(r.Context().Err(), context.Canceled) {
		return
	}
	var invalid *domain.ValidationError
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(r.Context().Err(), context.DeadlineExceeded):
		httpresponse.Error(w, http.StatusGatewayTimeout, httpresponse.RequestTimeout, "Request timed out")
	case errors.As(err, &invalid):
		httpresponse.Invalid(w, invalid.Field, "Invalid login field: "+invalid.Field)
	case errors.Is(err, domain.ErrNotFound):
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Login configuration not found")
	case errors.Is(err, domain.ErrProviderNotFound):
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Provider not found")
	case errors.Is(err, domain.ErrInactive):
		httpresponse.Error(w, http.StatusConflict, "conflict", "Login configuration is inactive")
	case errors.Is(err, domain.ErrQueueUnavailable):
		httpresponse.Error(w, http.StatusServiceUnavailable, httpresponse.QueueUnavailable, "Login queue unavailable")
	default:
		// PostgreSQL details can contain configuration inputs, so never log the raw error here.
		slog.ErrorContext(r.Context(), "login configuration operation failed")
		httpresponse.Error(w, http.StatusInternalServerError, httpresponse.ServerError, "Internal server error")
	}
}
