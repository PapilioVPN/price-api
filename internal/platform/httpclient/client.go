// Package httpclient materializes bounded responses using a caller-owned HTTP transport.
package httpclient

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/http/httpguts"

	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
)

var (
	ErrInvalidRequest   = errors.New("invalid outgoing HTTP request")
	ErrResponseTooLarge = errors.New("HTTP response exceeds configured size limit")
	ErrReadResponse     = errors.New("read HTTP response")
)

// Response owns bytes and headers, never a borrowed response body. On a body-read
// failure it retains the received status/headers, with no partial body.
type Response struct {
	StatusCode int
	Headers    http.Header
	Body       []byte
}

// Client borrows its HTTP client/transport and requires an explicit response bound.
type Client struct {
	HTTP             *http.Client
	MaxResponseBytes int64
}

// Do sends a rendered request, reads a bounded response and closes its body before
// returning. Cookie/redirect state is explicit; the shared client is never mutated.
func (c Client) Do(ctx context.Context, input httpconfig.Request) (Response, error) {
	if err := ctx.Err(); err != nil {
		return Response{}, err
	}
	if c.HTTP == nil || c.MaxResponseBytes <= 0 || c.MaxResponseBytes == math.MaxInt64 || input.Timeout <= 0 {
		return Response{}, ErrInvalidRequest
	}
	target, err := url.Parse(input.URL)
	if err != nil {
		return Response{}, errors.Join(ErrInvalidRequest, err)
	}
	if (target.Scheme != "http" && target.Scheme != "https") || target.Host == "" {
		return Response{}, ErrInvalidRequest
	}
	query, err := url.ParseQuery(target.RawQuery)
	if err != nil {
		return Response{}, errors.Join(ErrInvalidRequest, err)
	}
	for key, values := range input.Query {
		for _, value := range values {
			query.Add(key, value)
		}
	}
	target.RawQuery = query.Encode()
	ctx, cancel := context.WithTimeout(ctx, input.Timeout)
	defer cancel()
	var body io.Reader
	if input.Body != nil {
		body = strings.NewReader(*input.Body)
	}
	request, err := http.NewRequestWithContext(ctx, input.Method, target.String(), body)
	if err != nil {
		return Response{}, errors.Join(ErrInvalidRequest, err)
	}
	for key, values := range input.Headers {
		if !httpguts.ValidHeaderFieldName(key) {
			return Response{}, ErrInvalidRequest
		}
		for _, value := range values {
			if !httpguts.ValidHeaderFieldValue(value) {
				return Response{}, ErrInvalidRequest
			}
			request.Header.Add(key, value)
		}
	}
	if host := request.Header.Get("Host"); host != "" {
		request.Host = host
		request.Header.Del("Host")
	}
	client := *c.HTTP
	client.Jar = nil
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(request)
	if err != nil {
		return Response{}, err
	}
	result := Response{StatusCode: response.StatusCode, Headers: response.Header.Clone()}
	data, readErr := io.ReadAll(io.LimitReader(response.Body, c.MaxResponseBytes+1))
	closeErr := response.Body.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		return result, errors.Join(ErrReadResponse, err)
	}
	if int64(len(data)) > c.MaxResponseBytes {
		return result, ErrResponseTooLarge
	}
	result.Body = data
	return result, nil
}
