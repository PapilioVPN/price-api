package domain

import "errors"

var (
	// ErrCodeConflict indicates that the exact symbol code is already registered.
	ErrCodeConflict = errors.New("symbol code already exists")
	// ErrNotFound indicates that the requested individual symbol does not exist.
	ErrNotFound = errors.New("symbol not found")
	// ErrAssetNotFound indicates that a symbol's requested parent asset does not exist.
	ErrAssetNotFound = errors.New("symbol asset not found")
	// ErrInvalidInput identifies rejected service input; ValidationError names the field.
	ErrInvalidInput = errors.New("invalid symbol input")
)

// ValidationError identifies an invalid field while preserving the validation cause.
type ValidationError struct {
	Field string
	Cause error
}

func (e *ValidationError) Error() string        { return "invalid symbol input: " + e.Field }
func (e *ValidationError) Unwrap() error        { return e.Cause }
func (e *ValidationError) Is(target error) bool { return target == ErrInvalidInput }
