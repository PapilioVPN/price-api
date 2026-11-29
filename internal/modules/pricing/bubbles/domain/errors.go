package domain

import "errors"

var (
	ErrNotFound         = errors.New("bubble pricing settings not found")
	ErrBubbleNotFound   = errors.New("bubble definition not found")
	ErrAssetNotFound    = errors.New("bubble reference asset not found")
	ErrSymbolNotFound   = errors.New("bubble reference symbol not found")
	ErrGroupNotFound    = errors.New("bubble reference group not found")
	ErrInvalidInput     = errors.New("invalid bubble pricing settings input")
	ErrInvalidRun       = errors.New("invalid bubble calculation input")
	ErrQueueUnavailable = errors.New("bubble calculation queue unavailable")
)

// ValidationError identifies the invalid field while preserving its cause.
type ValidationError struct {
	Field string
	Cause error
}

func (e *ValidationError) Error() string        { return "invalid bubble pricing settings field: " + e.Field }
func (e *ValidationError) Unwrap() error        { return e.Cause }
func (e *ValidationError) Is(target error) bool { return target == ErrInvalidInput }
