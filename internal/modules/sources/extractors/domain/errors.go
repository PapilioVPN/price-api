package domain

import "errors"

var (
	ErrNotFound        = errors.New("extractor not found")
	ErrInvalidInput    = errors.New("invalid extractor input")
	ErrCodeConflict    = errors.New("extractor code already exists")
	ErrFetcherNotFound = errors.New("extractor fetcher not found")
	ErrSymbolNotFound  = errors.New("extractor symbol not found")
)

// ValidationError identifies a rejected field without exposing configured paths.
// The native validation or path-parser cause remains inspectable through Unwrap.
type ValidationError struct {
	Field string
	Cause error
}

func (e *ValidationError) Error() string        { return "invalid extractor input: " + e.Field }
func (e *ValidationError) Unwrap() error        { return e.Cause }
func (e *ValidationError) Is(target error) bool { return target == ErrInvalidInput }
