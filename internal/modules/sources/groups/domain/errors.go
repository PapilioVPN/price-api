package domain

import "errors"

var (
	// ErrNotFound identifies an absent individual group definition.
	ErrNotFound = errors.New("group not found")
	// ErrCodeConflict identifies an already registered exact group code.
	ErrCodeConflict = errors.New("group code already exists")
	// ErrInUse identifies a group still referenced by a provider.
	ErrInUse = errors.New("group is used by providers")
	// ErrInvalidInput identifies rejected service input.
	ErrInvalidInput = errors.New("invalid group input")
)

// ValidationError identifies the rejected field while preserving its cause.
type ValidationError struct {
	Field string
	Cause error
}

func (e *ValidationError) Error() string        { return "invalid group input: " + e.Field }
func (e *ValidationError) Unwrap() error        { return e.Cause }
func (e *ValidationError) Is(target error) bool { return target == ErrInvalidInput }
