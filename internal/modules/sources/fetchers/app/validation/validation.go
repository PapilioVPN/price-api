// Package validation checks application inputs without storage or transport I/O.
package validation

import (
	"errors"

	"github.com/go-playground/validator/v10"
	"github.com/go-playground/validator/v10/non-standard/validators"

	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/domain"
	"github.com/PapilioVPN/price-api/internal/shared/httpconfig"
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

// Create checks a complete creation request, including explicit null values.
func Create(input domain.CreateInput) error {
	if err := checkField("provider_id", input.ProviderID, "gt=0"); err != nil {
		return err
	}
	if err := checkField("code", input.Code, "required,notblank,max=55"); err != nil {
		return err
	}
	if err := checkField("title", input.Title, "required,notblank,max=55"); err != nil {
		return err
	}
	if input.IsActive.IsNull() {
		return invalid("is_active", errors.New("null is not allowed"))
	}
	if err := checkField("poll_interval", input.PollInterval, "gt=0"); err != nil {
		return err
	}
	return validateRequest(input.Request)
}

// Changes checks only supplied fields and preserves omission versus clearing.
func Changes(changes domain.Changes) error {
	if !changes.Title.IsSpecified() && !changes.IsActive.IsSpecified() && !changes.Request.IsSpecified() && !changes.PollInterval.IsSpecified() {
		return invalid("changes", errors.New("at least one mutable field is required"))
	}
	if changes.Title.IsSpecified() {
		if changes.Title.IsNull() {
			return invalid("title", errors.New("null is not allowed"))
		}
		if err := checkField("title", changes.Title.GetOrEmpty(), "required,notblank,max=55"); err != nil {
			return err
		}
	}
	if changes.IsActive.IsNull() {
		return invalid("is_active", errors.New("null is not allowed"))
	}
	if changes.PollInterval.IsSpecified() {
		if changes.PollInterval.IsNull() {
			return invalid("poll_interval", errors.New("null is not allowed"))
		}
		if err := checkField("poll_interval", changes.PollInterval.GetOrEmpty(), "gt=0"); err != nil {
			return err
		}
	}
	if changes.Request.IsSpecified() {
		if changes.Request.IsNull() {
			return invalid("request", errors.New("null is not allowed"))
		}
		return validateRequest(changes.Request.GetOrEmpty())
	}
	return nil
}

func validateRequest(request httpconfig.Request) error {
	if field, err := httpconfig.Validate(request); err != nil {
		return invalid("request."+field, err)
	}
	return nil
}

// IDs checks a set of positive identities, allowing an empty set.
func IDs(field string, value []int64) error { return checkField(field, value, "dive,gt=0") }

// Codes checks a set of exact codes, allowing an empty set.
func Codes(field string, value []string) error {
	return checkField(field, value, "dive,required,notblank,max=55")
}

// ID checks a positive record identity.
func ID(field string, value int64) error { return checkField(field, value, "gt=0") }

// Code checks one exact code without normalization.
func Code(field string, value string) error {
	return checkField(field, value, "required,notblank,max=55")
}
