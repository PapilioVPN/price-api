package domain

import "errors"

var (
	ErrProviderNotFound  = errors.New("login provider not found")
	ErrNotFound          = errors.New("login configuration not found")
	ErrInvalidInput      = errors.New("invalid login input")
	ErrInactive          = errors.New("login configuration is inactive")
	ErrAutoLoginDisabled = errors.New("automatic login is disabled")
	ErrQueueUnavailable  = errors.New("login queue unavailable")
	ErrResponseTooLarge  = errors.New("login response exceeds configured size limit")
)

// ValidationError identifies a rejected field without including configured values.
type ValidationError struct {
	Field string
	Cause error
}

func (e *ValidationError) Error() string        { return "invalid login input: " + e.Field }
func (e *ValidationError) Unwrap() error        { return e.Cause }
func (e *ValidationError) Is(target error) bool { return target == ErrInvalidInput }
