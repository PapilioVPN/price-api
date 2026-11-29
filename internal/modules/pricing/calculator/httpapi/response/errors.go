package response

import (
	"context"
	"errors"
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httpresponse"
)

func Error(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(r.Context().Err(), context.Canceled) {
		return
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(r.Context().Err(), context.DeadlineExceeded):
		httpresponse.Error(w, http.StatusGatewayTimeout, httpresponse.RequestTimeout, "Request timed out")
	case errors.Is(err, domain.ErrInvalidInput):
		httpresponse.Invalid(w, "", "Invalid calculator run request")
	case errors.Is(err, domain.ErrQueueUnavailable):
		httpresponse.Error(w, http.StatusServiceUnavailable, httpresponse.QueueUnavailable, "Calculator queue unavailable")
	default:
		httpresponse.Error(w, http.StatusInternalServerError, httpresponse.ServerError, "Internal server error")
	}
}
