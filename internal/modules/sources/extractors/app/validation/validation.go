// Package validation checks application inputs without storage or transport I/O.
package validation

import (
	"errors"

	"github.com/antchfx/xpath"
	"github.com/go-playground/validator/v10"
	"github.com/go-playground/validator/v10/non-standard/validators"
	"github.com/ohler55/ojg/jp"

	"github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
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
	if err := checkField("fetcher_id", input.FetcherID, "gt=0"); err != nil {
		return err
	}
	if err := checkField("symbol_id", input.SymbolID, "gt=0"); err != nil {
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
	return validateMapping(input.Format, input.Fields)
}

// Changes checks only supplied fields and preserves omission versus clearing.
func Changes(changes domain.Changes) error {
	if !changes.Title.IsSpecified() && !changes.IsActive.IsSpecified() && !changes.Format.IsSpecified() && !changes.Fields.IsSpecified() {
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
	if changes.Format.IsNull() {
		return invalid("format", errors.New("null is not allowed"))
	}
	if changes.Fields.IsNull() {
		return invalid("fields", errors.New("null is not allowed"))
	}
	if changes.Format.IsSpecified() || changes.Fields.IsSpecified() {
		if !changes.Format.IsSpecified() {
			return invalid("format", errors.New("format is required with fields"))
		}
		if !changes.Fields.IsSpecified() {
			return invalid("fields", errors.New("fields are required with format"))
		}
		return validateMapping(changes.Format.GetOrEmpty(), changes.Fields.GetOrEmpty())
	}
	return nil
}

// Compile declared paths with their native SDK; do not read provider responses here.
func validateMapping(format domain.Format, fields domain.Fields) error {
	if err := checkField("format", format, "oneof=json xml html"); err != nil {
		return err
	}
	configured := false
	for _, field := range []struct {
		name    string
		mapping *domain.Field
	}{
		{"price", fields.Price}, {"buy_price", fields.BuyPrice},
		{"sell_price", fields.SellPrice}, {"fee", fields.Fee},
	} {
		if field.mapping == nil {
			continue
		}
		configured = true
		prefix := "fields." + field.name
		if err := checkField(prefix+".path", field.mapping.Path, "required,notblank"); err != nil {
			return err
		}
		if err := checkField(prefix+".on_missing", field.mapping.OnMissing, "oneof=error market_closed omit"); err != nil {
			return err
		}
		var err error
		switch format {
		case domain.FormatJSON:
			_, err = jp.ParseString(field.mapping.Path)
		case domain.FormatXML, domain.FormatHTML:
			_, err = xpath.Compile(field.mapping.Path)
		}
		if err != nil {
			return invalid(prefix+".path", err)
		}
	}
	if !configured {
		return invalid("fields", errors.New("at least one field mapping is required"))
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
