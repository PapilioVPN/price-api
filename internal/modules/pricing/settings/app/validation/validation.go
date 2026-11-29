// Package validation checks application inputs without storage or transport I/O.
package validation

import (
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/go-playground/validator/v10/non-standard/validators"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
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

func checkField[T any](field string, value T, rules string) error {
	if err := inputValidator.Var(value, rules); err != nil {
		return invalid(field, err)
	}
	return nil
}

// Asynq's native @every scheduler truncates subsecond precision. Reject it rather
// than silently changing the configured interval; there is no business min/max preset.
func validateInterval(field string, interval time.Duration) error {
	if interval < time.Second || interval%time.Second != 0 {
		return invalid(field, errors.New("schedule interval must be a positive whole number of seconds"))
	}
	return nil
}

// Configuration checks a complete configuration without storage lookups.
func Configuration(input domain.Configuration) error {
	if err := validateInterval("engine_interval", input.EngineInterval); err != nil {
		return err
	}
	if err := checkField("max_concurrent_fetches", input.MaxConcurrentFetches, "gt=0"); err != nil {
		return err
	}
	if input.MaxConcurrentFetches > math.MaxInt32 {
		return invalid("max_concurrent_fetches", errors.New("value exceeds PostgreSQL integer capacity"))
	}
	return nil
}

// AssetConfiguration checks scheduling, aggregation and ordered group selection.
func AssetConfiguration(input domain.AssetConfiguration) error {
	if err := validateInterval("interval", input.Interval); err != nil {
		return err
	}
	switch input.Aggregation {
	case domain.AggregationMedian, domain.AggregationMean, domain.AggregationMin,
		domain.AggregationMax, domain.AggregationFirstQuartile, domain.AggregationThirdQuartile:
	default:
		return invalid("aggregation", errors.New("unsupported aggregation"))
	}
	seen := make(map[string]struct{}, len(input.GroupPriorities))
	for i, group := range input.GroupPriorities {
		field := fmt.Sprintf("group_priorities[%d]", i)
		if err := checkField(field+".group_code", group.GroupCode, "required,notblank,max=55"); err != nil {
			return err
		}
		if _, duplicate := seen[group.GroupCode]; duplicate {
			return invalid(field+".group_code", errors.New("group codes must be unique"))
		}
		if err := checkField(field+".priority", group.Priority, "gte=0"); err != nil {
			return err
		}
		seen[group.GroupCode] = struct{}{}
	}
	return nil
}

// IDs checks a set of positive identities, allowing an empty set.
func IDs(field string, value []int64) error { return checkField(field, value, "dive,gt=0") }

// ID checks a positive record identity.
func ID(field string, value int64) error { return checkField(field, value, "gt=0") }
