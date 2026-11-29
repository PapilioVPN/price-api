package domain

import "errors"

var (
	ErrNotFound            = errors.New("asset derivation not found")
	ErrAssetNotFound       = errors.New("derivation destination asset not found")
	ErrSourceAssetNotFound = errors.New("derivation source asset not found")
	ErrQueueUnavailable    = errors.New("derivation queue unavailable")
	ErrInvalidInput        = errors.New("invalid asset derivation input")
)

type ValidationError struct {
	Field string
	Cause error
}

func (e *ValidationError) Error() string        { return "invalid derivation field: " + e.Field }
func (e *ValidationError) Unwrap() error        { return e.Cause }
func (e *ValidationError) Is(target error) bool { return target == ErrInvalidInput }
