// Package httpgateway adapts outgoing HTTP results to provider login execution.
package httpgateway

import (
	"context"
	"errors"
	"net/http"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
	"github.com/PapilioVPN/price-api/internal/platform/httpclient"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
)

// Client borrows the process-owned transport and adapts login-specific errors.
type Client struct {
	HTTP             *http.Client
	MaxResponseBytes int64
}

func (c Client) Do(ctx context.Context, input httpconfig.Request) (domain.Response, error) {
	response, err := (httpclient.Client{HTTP: c.HTTP, MaxResponseBytes: c.MaxResponseBytes}).Do(ctx, input)
	if err != nil {
		if errors.Is(err, httpclient.ErrResponseTooLarge) {
			err = errors.Join(domain.ErrResponseTooLarge, err)
		}
		return domain.Response{}, err
	}
	return domain.Response{StatusCode: response.StatusCode, Headers: response.Headers, Body: response.Body}, nil
}
