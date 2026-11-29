package domain

import "errors"

var (
	ErrInvalidInput     = errors.New("invalid engine execution input")
	ErrHTTPStatus       = errors.New("fetcher returned an unsuccessful HTTP status")
	ErrNotFound         = errors.New("eligible fetcher configuration not found")
	ErrQueueUnavailable = errors.New("engine queue unavailable")
)

// RequestError preserves native causes without printing rendered credentials,
// URLs, request data or provider response content in logs and task errors.
type RequestError struct {
	Kind  FailureKind
	Cause error
}

func (e *RequestError) Error() string { return "fetcher request failed: " + string(e.Kind) }
func (e *RequestError) Unwrap() error { return e.Cause }

// ExtractionError retains selector/parser causes without printing response values.
type ExtractionError struct {
	Kind  FailureKind
	Path  string
	Cause error
}

func (e *ExtractionError) Error() string { return "quote extraction failed: " + string(e.Kind) }
func (e *ExtractionError) Unwrap() error { return e.Cause }

// Failure is retained diagnostic data, not a native Go error or retry policy.
// Gateways keep native causes in returned errors; cache adapters store this record.
// ResponseContent may contain only the configured, sanitized diagnostic excerpt,
// never credentials or an unbounded response body. Path identifies a failed selector.
type Failure struct {
	Kind            FailureKind
	Message         string
	HTTPStatusCode  *int
	Path            string
	ResponseContent string
}

// FailureKind identifies why an operation failed without choosing recovery behavior.
type FailureKind string

const (
	FailureConfiguration    FailureKind = "configuration"
	FailureNetwork          FailureKind = "network"
	FailureTimeout          FailureKind = "timeout"
	FailureHTTP             FailureKind = "http"
	FailureResponseRead     FailureKind = "response_read"
	FailureResponseTooLarge FailureKind = "response_too_large"
	FailureInvalidDocument  FailureKind = "invalid_document"
	FailureMissingPath      FailureKind = "missing_path"
	FailureAmbiguousValue   FailureKind = "ambiguous_value"
	FailureInvalidValue     FailureKind = "invalid_value"
)
