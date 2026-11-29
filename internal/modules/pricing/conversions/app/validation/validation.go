// Package validation checks application inputs without storage or transport I/O.
package validation

import (
	"github.com/go-playground/validator/v10"
	"github.com/go-playground/validator/v10/non-standard/validators"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
)

var inputValidator = newInputValidator()

func newInputValidator() *validator.Validate {
	v := validator.New()
	if err := v.RegisterValidation("notblank", validators.NotBlank); err != nil {
		panic(err)
	}
	return v
}

func check[T any](field string, value T, rules string) error {
	if err := inputValidator.Var(value, rules); err != nil {
		return &domain.ValidationError{Field: field, Cause: err}
	}
	return nil
}

// Configuration checks a complete configuration without storage lookups.
func Configuration(input domain.Configuration) error {
	if err := check("to_currency", input.ToCurrency, "oneof=rial usd"); err != nil {
		return err
	}
	// Native numeric validation accepts decimal text without expression syntax
	// or exponents; arithmetic and positivity use the calculation owner's parser.
	if err := check("multiplier", input.Multiplier, "required,numeric"); err != nil {
		return err
	}
	if err := check("divisor", input.Divisor, "required,numeric"); err != nil {
		return err
	}
	if err := check("rounding_increment", input.RoundingIncrement, "gt=0"); err != nil {
		return err
	}
	if input.ExchangeRateCode != "" {
		return check("exchange_rate_code", input.ExchangeRateCode, "notblank,max=55")
	}
	return nil
}

// IDs checks a set of positive identities, allowing an empty set.
func IDs(field string, value []int64) error { return check(field, value, "dive,gt=0") }

// ID checks a positive record identity.
func ID(field string, value int64) error { return check(field, value, "gt=0") }
