// Package httpconfig defines outgoing HTTP request configuration shared by source modules.
package httpconfig

import (
	"net/http"
	"net/url"
	"time"
)

// Request holds outgoing request data; execution belongs to the consuming module.
// Headers and Query preserve repeated values. Body is optional raw text, whose
// encoding is described by Content-Type. Timeout has no implicit default.
type Request struct {
	Method  string
	URL     string
	Headers http.Header
	Query   url.Values
	Body    *string
	Timeout time.Duration
}
