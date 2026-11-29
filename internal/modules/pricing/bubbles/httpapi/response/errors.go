package response

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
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
		httpresponse.Invalid(w, invalid.Field, "Invalid bubble pricing settings field: "+invalid.Field)
	case errors.Is(err, domain.ErrInvalidRun):
		httpresponse.Invalid(w, "", "Invalid bubble run request")
	case errors.Is(err, domain.ErrQueueUnavailable):
		httpresponse.Error(w, http.StatusServiceUnavailable, httpresponse.QueueUnavailable, "Bubble queue unavailable")
	case errors.Is(err, domain.ErrNotFound):
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Bubble pricing settings not found")
	case errors.Is(err, domain.ErrBubbleNotFound):
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Bubble not found")
	case errors.Is(err, domain.ErrAssetNotFound):
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Asset not found")
	case errors.Is(err, domain.ErrSymbolNotFound):
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Symbol not found")
	case errors.Is(err, domain.ErrGroupNotFound):
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Source group not found")
	default:
		slog.ErrorContext(r.Context(), "bubble pricing operation failed")
		httpresponse.Error(w, http.StatusInternalServerError, httpresponse.ServerError, "Internal server error")
	}
}
