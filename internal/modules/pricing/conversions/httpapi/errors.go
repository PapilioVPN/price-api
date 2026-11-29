package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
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
		httpresponse.Invalid(w, invalid.Field, "Invalid conversion field: "+invalid.Field)
	case errors.Is(err, domain.ErrNotFound):
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Conversion not found")
	case errors.Is(err, domain.ErrSymbolNotFound):
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Symbol not found")
	case errors.Is(err, domain.ErrExchangeRateNotFound):
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Exchange rate asset not found")
	default:
		slog.ErrorContext(r.Context(), "conversion operation failed")
		httpresponse.Error(w, http.StatusInternalServerError, httpresponse.ServerError, "Internal server error")
	}
}
