// Package httpgateway adapts HTTP results and native errors to fetcher execution.
package httpgateway

import (
	"context"
	"errors"
	"net"
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	"github.com/PapilioVPN/price-api/internal/platform/httpclient"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
)

// Client borrows the shared transport and requires the caller's response bound.
type Client struct {
	HTTP             *http.Client
	MaxResponseBytes int64
}

func (c Client) Do(ctx context.Context, input httpconfig.Request) (domain.Response, error) {
	response, err := (httpclient.Client{HTTP: c.HTTP, MaxResponseBytes: c.MaxResponseBytes}).Do(ctx, input)
	result := domain.Response{StatusCode: response.StatusCode, Headers: response.Headers, Body: response.Body}
	if err == nil {
		return result, nil
	}
	kind := domain.FailureNetwork
	var timeout net.Error
	switch {
	case errors.Is(err, httpclient.ErrInvalidRequest):
		kind = domain.FailureConfiguration
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		kind = domain.FailureTimeout
	case errors.Is(err, httpclient.ErrResponseTooLarge):
		kind = domain.FailureResponseTooLarge
	case errors.Is(err, httpclient.ErrReadResponse):
		kind = domain.FailureResponseRead
	}
	return result, &domain.RequestError{Kind: kind, Cause: err}
}
