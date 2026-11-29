package domain

import "errors"

var (
	// ErrNotFound identifies an absent individual bubble definition.
	ErrNotFound = errors.New("bubble not found")
	// ErrCodeConflict identifies an already registered exact bubble code.
	ErrCodeConflict = errors.New("bubble code already exists")
	// ErrInvalidInput identifies rejected service input.
	ErrInvalidInput = errors.New("invalid bubble input")
)

// ValidationError identifies the rejected field while preserving its cause.
type ValidationError struct {
	Field string
	Cause error
}

func (e *ValidationError) Error() string        { return "invalid bubble input: " + e.Field }
func (e *ValidationError) Unwrap() error        { return e.Cause }
func (e *ValidationError) Is(target error) bool { return target == ErrInvalidInput }
