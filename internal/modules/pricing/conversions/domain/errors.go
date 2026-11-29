package domain

import "errors"

var (
	ErrNotFound              = errors.New("conversion not found")
	ErrSymbolNotFound        = errors.New("conversion symbol not found")
	ErrExchangeRateNotFound  = errors.New("conversion exchange rate asset not found")
	ErrInvalidInput          = errors.New("invalid conversion input")
	ErrInvalidConversion     = errors.New("invalid price conversion")
	ErrConversionUnavailable = errors.New("price conversion input unavailable")
	ErrAmountOverflow        = errors.New("converted amount exceeds int64")
)

type ValidationError struct {
	Field string
	Cause error
}

func (e *ValidationError) Error() string        { return "invalid conversion field: " + e.Field }
func (e *ValidationError) Unwrap() error        { return e.Cause }
func (e *ValidationError) Is(target error) bool { return target == ErrInvalidInput }
