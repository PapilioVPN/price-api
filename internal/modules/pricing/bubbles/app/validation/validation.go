// Package validation checks application inputs without storage or transport I/O.
package validation

import (
	"errors"
	"fmt"

	"github.com/go-playground/validator/v10"
	"github.com/go-playground/validator/v10/non-standard/validators"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
)

var inputValidator = newInputValidator()

func newInputValidator() *validator.Validate {
	v := validator.New()
	if err := v.RegisterValidation("notblank", validators.NotBlank); err != nil {
		panic(err)
	}
	return v
}

func invalid(field string, err error) error { return &domain.ValidationError{Field: field, Cause: err} }

func check[T any](field string, value T, rules string) error {
	if err := inputValidator.Var(value, rules); err != nil {
		return invalid(field, err)
	}
	return nil
}

// Configuration checks a complete configuration without storage lookups.
func Configuration(input domain.Configuration) error {
	if err := check("symbol_codes", input.SymbolCodes, "unique,dive,required,notblank,max=55"); err != nil {
		return err
	}
	switch input.Aggregation {
	case settingsdomain.AggregationMedian, settingsdomain.AggregationMean, settingsdomain.AggregationMin,
		settingsdomain.AggregationMax, settingsdomain.AggregationFirstQuartile, settingsdomain.AggregationThirdQuartile:
	default:
		return invalid("aggregation", errors.New("unsupported aggregation"))
	}
	seen := make(map[string]struct{}, len(input.GroupPriorities))
	for i, group := range input.GroupPriorities {
		field := fmt.Sprintf("group_priorities[%d]", i)
		if err := check(field+".group_code", group.GroupCode, "required,notblank,max=55"); err != nil {
			return err
		}
		if _, duplicate := seen[group.GroupCode]; duplicate {
			return invalid(field+".group_code", errors.New("group codes must be unique"))
		}
		if err := check(field+".priority", group.Priority, "gte=0"); err != nil {
			return err
		}
		seen[group.GroupCode] = struct{}{}
	}
	return nil
}

// Codes checks a set of exact codes, allowing an empty set.
func Codes(field string, value []string) error {
	return check(field, value, "dive,required,notblank,max=55")
}

// Code checks one exact code without normalization.
func Code(field string, value string) error { return check(field, value, "required,notblank,max=55") }

// RunCode checks an exact execution code while preserving the run error contract.
func RunCode(code string) error {
	if err := inputValidator.Var(code, "required,notblank,max=55"); err != nil {
		return errors.Join(domain.ErrInvalidRun, err)
	}
	return nil
}

// RunCodes validates the requested set before service-owned deduplication.
func RunCodes(codes []string, maxSize int) error {
	if len(codes) == 0 || len(codes) > maxSize {
		return domain.ErrInvalidRun
	}
	for _, code := range codes {
		if err := RunCode(code); err != nil {
			return err
		}
	}
	return nil
}
