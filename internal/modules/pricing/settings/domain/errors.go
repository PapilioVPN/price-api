package domain

import "errors"

var (
	ErrAssetNotFound = errors.New("pricing settings asset not found")
	ErrGroupNotFound = errors.New("pricing settings source group not found")
	ErrNotFound      = errors.New("pricing settings not found")
	ErrInvalidInput  = errors.New("invalid pricing settings input")
)

// ValidationError identifies an invalid field without exposing configured values.
type ValidationError struct {
	Field string
	Cause error
}

func (e *ValidationError) Error() string        { return "invalid pricing settings field: " + e.Field }
func (e *ValidationError) Unwrap() error        { return e.Cause }
func (e *ValidationError) Is(target error) bool { return target == ErrInvalidInput }
