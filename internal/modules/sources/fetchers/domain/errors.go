package domain

import "errors"

var (
	ErrNotFound         = errors.New("fetcher not found")
	ErrInvalidInput     = errors.New("invalid fetcher input")
	ErrCodeConflict     = errors.New("fetcher code already exists")
	ErrProviderNotFound = errors.New("fetcher provider not found")
)

// ValidationError identifies rejected input while preserving its cause.
type ValidationError struct {
	Field string
	Cause error
}

func (e *ValidationError) Error() string        { return "invalid fetcher input: " + e.Field }
func (e *ValidationError) Unwrap() error        { return e.Cause }
func (e *ValidationError) Is(target error) bool { return target == ErrInvalidInput }
