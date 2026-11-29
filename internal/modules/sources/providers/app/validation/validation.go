// Package validation checks application inputs without storage or transport I/O.
package validation

import (
	"errors"
	"strings"

	"github.com/go-playground/validator/v10"
	"github.com/go-playground/validator/v10/non-standard/validators"

	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
)

const (
	websiteRules = "required,max=255,http_url,excludesall= \t\r\n"
	iconRules    = "required,max=255,uri,http_url|startswith=/,excludesall= \t\r\n"
	colorRules   = "hexcolor,max=7"
)

var inputValidator = newInputValidator()

func newInputValidator() *validator.Validate {
	v := validator.New()
	if err := v.RegisterValidation("notblank", validators.NotBlank); err != nil {
		panic(err)
	}
	return v
}

func checkField[T any](field string, value T, rules string) error {
	if err := inputValidator.Var(value, rules); err != nil {
		return &domain.ValidationError{Field: field, Cause: err}
	}
	return nil
}

// Create checks a complete creation request, including explicit null values.
func Create(input domain.CreateInput) error {
	if err := checkField("group_id", input.GroupID, "gt=0"); err != nil {
		return err
	}
	if err := checkField("code", input.Code, "required,notblank,max=55"); err != nil {
		return err
	}
	if err := checkField("title", input.Title, "required,notblank,max=55"); err != nil {
		return err
	}
	if input.IsActive.IsNull() {
		return &domain.ValidationError{Field: "is_active", Cause: errors.New("null is not allowed")}
	}
	if input.WebsiteURL != nil {
		if err := checkField("website_url", *input.WebsiteURL, websiteRules); err != nil {
			return err
		}
	}
	if input.Color != nil {
		if err := checkField("color", *input.Color, colorRules); err != nil {
			return err
		}
	}
	if input.IconURL != nil {
		return checkField("icon_url", *input.IconURL, iconRules)
	}
	return nil
}

// Changes checks only supplied fields and preserves omission versus clearing.
func Changes(changes domain.Changes) error {
	if !changes.GroupID.IsSpecified() && !changes.Title.IsSpecified() && !changes.IsActive.IsSpecified() &&
		!changes.WebsiteURL.IsSpecified() && !changes.IconURL.IsSpecified() && !changes.Color.IsSpecified() {
		return &domain.ValidationError{Field: "changes", Cause: errors.New("at least one mutable field is required")}
	}
	if changes.GroupID.IsSpecified() {
		if changes.GroupID.IsNull() {
			return &domain.ValidationError{Field: "group_id", Cause: errors.New("null is not allowed")}
		}
		if err := checkField("group_id", changes.GroupID.GetOrEmpty(), "gt=0"); err != nil {
			return err
		}
	}
	if changes.Title.IsSpecified() {
		if changes.Title.IsNull() {
			return &domain.ValidationError{Field: "title", Cause: errors.New("null is not allowed")}
		}
		if err := checkField("title", changes.Title.GetOrEmpty(), "required,notblank,max=55"); err != nil {
			return err
		}
	}
	if changes.IsActive.IsNull() {
		return &domain.ValidationError{Field: "is_active", Cause: errors.New("null is not allowed")}
	}
	if changes.WebsiteURL.IsSpecified() && !changes.WebsiteURL.IsNull() {
		if err := checkField("website_url", changes.WebsiteURL.GetOrEmpty(), websiteRules); err != nil {
			return err
		}
	}
	if changes.Color.IsSpecified() && !changes.Color.IsNull() {
		if err := checkField("color", changes.Color.GetOrEmpty(), colorRules); err != nil {
			return err
		}
	}
	if changes.IconURL.IsSpecified() && !changes.IconURL.IsNull() {
		return checkField("icon_url", changes.IconURL.GetOrEmpty(), iconRules)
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

// Credentials checks named authentication values; nil clears the stored map.
func Credentials(values map[string]string) error {
	for name := range values {
		if strings.TrimSpace(name) == "" {
			return &domain.ValidationError{Field: "credentials", Cause: errors.New("credential names must be nonblank")}
		}
	}
	return nil
}
