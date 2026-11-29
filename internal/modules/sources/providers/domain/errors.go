package domain

import "errors"

var (
	ErrNotFound      = errors.New("provider not found")
	ErrInvalidInput  = errors.New("invalid provider input")
	ErrCodeConflict  = errors.New("provider code already exists")
	ErrGroupNotFound = errors.New("source group not found")
)

// ValidationError identifies rejected input while preserving its cause.
type ValidationError struct {
	Field string
	Cause error
}

func (e *ValidationError) Error() string        { return "invalid provider input: " + e.Field }
func (e *ValidationError) Unwrap() error        { return e.Cause }
func (e *ValidationError) Is(target error) bool { return target == ErrInvalidInput }
