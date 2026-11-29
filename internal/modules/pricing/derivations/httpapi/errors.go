package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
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
		httpresponse.Invalid(w, invalid.Field, "Invalid derivation field: "+invalid.Field)
	case errors.Is(err, domain.ErrNotFound):
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Derivation not found")
	case errors.Is(err, domain.ErrAssetNotFound):
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Destination asset not found")
	case errors.Is(err, domain.ErrSourceAssetNotFound):
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Source asset not found")
	default:
		slog.ErrorContext(r.Context(), "derivation operation failed")
		httpresponse.Error(w, http.StatusInternalServerError, httpresponse.ServerError, "Internal server error")
	}
}
