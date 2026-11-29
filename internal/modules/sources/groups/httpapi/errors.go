package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/sources/groups/domain"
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
		httpresponse.Invalid(w, invalid.Field, "Invalid group field: "+invalid.Field)
	case errors.Is(err, domain.ErrNotFound):
		httpresponse.Error(w, http.StatusNotFound, httpresponse.NotFound, "Group not found")
	case errors.Is(err, domain.ErrCodeConflict):
		httpresponse.Error(w, http.StatusConflict, "group_code_conflict", "Group code already exists")
	case errors.Is(err, domain.ErrInUse):
		httpresponse.Error(w, http.StatusConflict, "group_has_providers", "Group is used by providers")
	default:
		slog.ErrorContext(r.Context(), "group definition operation failed", "error", err)
		httpresponse.Error(w, http.StatusInternalServerError, httpresponse.ServerError, "Internal server error")
	}
}
