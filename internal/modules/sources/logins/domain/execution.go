package domain

import "net/http"

// Response owns materialized data, never an open network response body.
type Response struct {
	StatusCode int
	Headers    http.Header
	Body       []byte
}

// StepError preserves the native cause without printing URLs, inputs or response bodies.
type StepError struct {
	Step      string
	Operation string
	Cause     error
}

func (e *StepError) Error() string { return "login step " + e.Step + " failed: " + e.Operation }
func (e *StepError) Unwrap() error { return e.Cause }
