package validation_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/go-playground/validator/v10"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
)

func TestDerivationValidationKeepsExactPositiveFactors(t *testing.T) {
	for _, factor := range []string{"4.331802000000000001", "001.2300", "+0.001", strings.Repeat("9", 400), "0." + strings.Repeat("0", 400) + "1"} {
		input := domain.Configuration{SourceAssetCode: "BASE", Multiplier: factor, Divisor: factor, RoundingIncrement: 9007199254740993}
		value, err := validation.Configuration(strings.Repeat("ط", 55), input)
		if err != nil || value.Multiplier != factor || value.Divisor != factor || value.RoundingIncrement != input.RoundingIncrement {
			t.Fatal("exact positive factor rejected or changed", factor, value, err)
		}
	}
}

func TestDerivationValidationRejectsInvalidConfiguration(t *testing.T) {
	for _, test := range []struct {
		name, code, field string
		change            func(*domain.Configuration)
	}{
		{"missing destination", "", "asset_code", func(*domain.Configuration) {}},
		{"blank destination", " \t", "asset_code", func(*domain.Configuration) {}},
		{"long destination", strings.Repeat("ط", 56), "asset_code", func(*domain.Configuration) {}},
		{"missing source", "DEST", "source_asset_code", func(v *domain.Configuration) { v.SourceAssetCode = "" }},
		{"blank source", "DEST", "source_asset_code", func(v *domain.Configuration) { v.SourceAssetCode = " \n" }},
		{"long source", "DEST", "source_asset_code", func(v *domain.Configuration) { v.SourceAssetCode = strings.Repeat("a", 56) }},
		{"self reference", "DEST", "source_asset_code", func(v *domain.Configuration) { v.SourceAssetCode = "DEST" }},
		{"missing multiplier", "DEST", "multiplier", func(v *domain.Configuration) { v.Multiplier = "" }},
		{"zero multiplier", "DEST", "multiplier", func(v *domain.Configuration) { v.Multiplier = "0.000" }},
		{"negative multiplier", "DEST", "multiplier", func(v *domain.Configuration) { v.Multiplier = "-1" }},
		{"expression", "DEST", "multiplier", func(v *domain.Configuration) { v.Multiplier = "price * 2" }},
		{"exponent", "DEST", "multiplier", func(v *domain.Configuration) { v.Multiplier = "1e999999" }},
		{"fraction", "DEST", "multiplier", func(v *domain.Configuration) { v.Multiplier = "1/3" }},
		{"non-finite", "DEST", "multiplier", func(v *domain.Configuration) { v.Multiplier = "NaN" }},
		{"missing divisor", "DEST", "divisor", func(v *domain.Configuration) { v.Divisor = "" }},
		{"zero divisor", "DEST", "divisor", func(v *domain.Configuration) { v.Divisor = "-0.00" }},
		{"negative divisor", "DEST", "divisor", func(v *domain.Configuration) { v.Divisor = "-1" }},
		{"fraction divisor", "DEST", "divisor", func(v *domain.Configuration) { v.Divisor = "1/3" }},
		{"whitespace divisor", "DEST", "divisor", func(v *domain.Configuration) { v.Divisor = " 1 " }},
		{"missing increment", "DEST", "rounding_increment", func(v *domain.Configuration) { v.RoundingIncrement = 0 }},
		{"negative increment", "DEST", "rounding_increment", func(v *domain.Configuration) { v.RoundingIncrement = -1000 }},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := domain.Configuration{SourceAssetCode: "BASE", Multiplier: "4.331802", Divisor: "1", RoundingIncrement: 1000}
			test.change(&input)
			_, err := validation.Configuration(test.code, input)
			var invalid *domain.ValidationError
			if !errors.Is(err, domain.ErrInvalidInput) || !errors.As(err, &invalid) || invalid.Field != test.field || errors.Unwrap(err) == nil {
				t.Fatal("invalid input lost its field or cause", err)
			}
		})
	}
	_, err := validation.Configuration("", domain.Configuration{})
	var native validator.ValidationErrors
	if !errors.As(err, &native) {
		t.Fatal("native validation cause lost", err)
	}
}
