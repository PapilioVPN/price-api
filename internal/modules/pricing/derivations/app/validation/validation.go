// Package validation checks application inputs without storage or transport I/O.
package validation

import (
	"errors"
	"math/big"

	"github.com/go-playground/validator/v10"
	"github.com/go-playground/validator/v10/non-standard/validators"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
)

var inputValidator = newInputValidator()

func newInputValidator() *validator.Validate {
	v := validator.New()
	if err := v.RegisterValidation("notblank", validators.NotBlank); err != nil {
		panic(err)
	}
	return v
}

func invalid(field string, cause error) error {
	return &domain.ValidationError{Field: field, Cause: cause}
}

func check[T any](field string, value T, rules string) error {
	if err := inputValidator.Var(value, rules); err != nil {
		return invalid(field, err)
	}
	return nil
}

// Configuration checks a complete configuration without storage lookups.
func Configuration(code string, input domain.Configuration) (domain.Derivation, error) {
	if err := check("asset_code", code, "required,notblank,max=55"); err != nil {
		return domain.Derivation{}, err
	}
	if err := check("source_asset_code", input.SourceAssetCode, "required,notblank,max=55"); err != nil {
		return domain.Derivation{}, err
	}
	if code == input.SourceAssetCode {
		return domain.Derivation{}, invalid("source_asset_code", errors.New("source and destination must differ"))
	}
	for _, factor := range []struct{ field, text string }{
		{"multiplier", input.Multiplier}, {"divisor", input.Divisor},
	} {
		// Native numeric validation excludes expressions, fractions and exponents.
		// Sign is checked exactly, without float64 overflow or underflow.
		if err := check(factor.field, factor.text, "required,numeric"); err != nil {
			return domain.Derivation{}, err
		}
		value, ok := new(big.Rat).SetString(factor.text)
		if !ok || value.Sign() <= 0 {
			return domain.Derivation{}, invalid(factor.field, errors.New("factor must be positive"))
		}
	}
	if err := check("rounding_increment", input.RoundingIncrement, "gt=0"); err != nil {
		return domain.Derivation{}, err
	}
	return domain.Derivation{AssetCode: code, SourceAssetCode: input.SourceAssetCode,
		Multiplier: input.Multiplier, Divisor: input.Divisor, RoundingIncrement: input.RoundingIncrement}, nil
}

// UniqueTargets rejects duplicate destination codes before any lookup or write.
func UniqueTargets(inputs []domain.SaveInput) error {
	return check("derivations", inputs, "unique=AssetCode")
}

// Codes checks a set of exact codes, allowing an empty set.
func Codes(field string, value []string) error {
	return check(field, value, "dive,required,notblank,max=55")
}

// Code checks one exact code without normalization.
func Code(field string, value string) error { return check(field, value, "required,notblank,max=55") }
