package httpconfig

import (
	"errors"
	"strings"

	"github.com/go-playground/validator/v10"
	"golang.org/x/net/http/httpguts"
)

var requestValidator = validator.New()

// Validate checks declarations without rendering credentials or sending requests.
// On failure it returns the request field and native cause for the caller to contextualize.
// Dynamic URLs still require validation after rendering.
func Validate(request Request) (string, error) {
	// HTTP methods and header names use the same token grammar.
	if !httpguts.ValidHeaderFieldName(request.Method) {
		return "method", errors.New("HTTP method must be a token")
	}
	if err := requestValidator.Var(request.Timeout, "gt=0"); err != nil {
		return "timeout", err
	}
	if strings.TrimSpace(request.URL) == "" {
		return "url", errors.New("URL must be nonblank")
	}
	if _, err := ParseTemplate(request.URL); err != nil {
		return "url", err
	}
	if !strings.Contains(request.URL, "{{") {
		if err := requestValidator.Var(request.URL, "http_url"); err != nil {
			return "url", err
		}
	}
	for name, values := range request.Headers {
		if !httpguts.ValidHeaderFieldName(name) {
			return "headers", errors.New("invalid header name")
		}
		for _, value := range values {
			if !httpguts.ValidHeaderFieldValue(value) {
				return "headers", errors.New("invalid header value")
			}
			if _, err := ParseTemplate(value); err != nil {
				return "headers", err
			}
		}
	}
	for _, values := range request.Query {
		for _, value := range values {
			if _, err := ParseTemplate(value); err != nil {
				return "query", err
			}
		}
	}
	if request.Body != nil {
		if _, err := ParseTemplate(*request.Body); err != nil {
			return "body", err
		}
	}
	return "", nil
}
