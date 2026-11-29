package httpconfig

import (
	"bytes"
	"net/http"
	"net/url"
	"text/template"
	"time"
)

// PreparedRequest holds immutable parsed templates; each Render uses fresh bindings and buffers.
type PreparedRequest struct {
	method         string
	timeout        time.Duration
	url, body      *template.Template
	headers, query map[string][]*template.Template
}

// PrepareRequest parses one request configuration without credentials or I/O.
func PrepareRequest(input Request) (*PreparedRequest, error) {
	result := &PreparedRequest{method: input.Method, timeout: input.Timeout}
	var err error
	if result.url, err = ParseTemplate(input.URL); err != nil {
		return nil, err
	}
	if input.Body != nil {
		if result.body, err = ParseTemplate(*input.Body); err != nil {
			return nil, err
		}
	}
	if result.headers, err = prepareValues(input.Headers); err != nil {
		return nil, err
	}
	if result.query, err = prepareValues(input.Query); err != nil {
		return nil, err
	}
	return result, nil
}

func prepareValues(input map[string][]string) (map[string][]*template.Template, error) {
	result := make(map[string][]*template.Template, len(input))
	for name, values := range input {
		for _, value := range values {
			parsed, err := ParseTemplate(value)
			if err != nil {
				return nil, err
			}
			result[name] = append(result[name], parsed)
		}
	}
	return result, nil
}

// RenderText executes a prepared template without retaining the supplied bindings.
func RenderText[T any](parsed *template.Template, data T) (string, error) {
	var output bytes.Buffer
	err := parsed.Execute(&output, data)
	return output.String(), err
}

func renderValues[T any](input map[string][]*template.Template, data T) (map[string][]string, error) {
	result := make(map[string][]string, len(input))
	for name, values := range input {
		for _, value := range values {
			text, err := RenderText(value, data)
			if err != nil {
				return nil, err
			}
			result[name] = append(result[name], text)
		}
	}
	return result, nil
}

// Render returns independent request data. Concurrent calls must supply their own immutable bindings.
func Render[T any](r *PreparedRequest, data T) (Request, error) {
	result := Request{Method: r.method, Timeout: r.timeout}
	var err error
	if result.URL, err = RenderText(r.url, data); err != nil {
		return Request{}, err
	}
	if r.body != nil {
		body, err := RenderText(r.body, data)
		if err != nil {
			return Request{}, err
		}
		result.Body = &body
	}
	headers, err := renderValues(r.headers, data)
	if err != nil {
		return Request{}, err
	}
	query, err := renderValues(r.query, data)
	if err != nil {
		return Request{}, err
	}
	result.Headers, result.Query = http.Header(headers), url.Values(query)
	return result, nil
}
