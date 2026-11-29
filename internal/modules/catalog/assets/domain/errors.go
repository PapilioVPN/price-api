package domain

import "errors"

var (
	// ErrNotFound indicates that an individual asset does not exist.
	ErrNotFound = errors.New("asset not found")
	// ErrCodeConflict indicates that the exact asset code is already registered.
	ErrCodeConflict = errors.New("asset code already exists")
	// ErrInvalidInput identifies rejected service input; ValidationError names the field.
	ErrInvalidInput = errors.New("invalid asset input")
)

// ValidationError identifies the rejected input without formatting its value.
type ValidationError struct {
	Field string
	Cause error
}

func (e *ValidationError) Error() string        { return "invalid asset input: " + e.Field }
func (e *ValidationError) Unwrap() error        { return e.Cause }
func (e *ValidationError) Is(target error) bool { return target == ErrInvalidInput }
