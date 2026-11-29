package domain

import "net/http"

// Response contains materialized HTTP data for extraction and login-trigger checks.
// It stays internal to execution; it is neither a price snapshot nor a task payload.
type Response struct {
	StatusCode int
	Headers    http.Header
	Body       []byte
}
