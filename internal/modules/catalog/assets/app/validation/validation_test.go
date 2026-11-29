package validation_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/domain"
)

func TestCreateValidation(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*domain.CreateInput)
		field  string
	}{
		{"empty code", func(i *domain.CreateInput) { i.Code = "" }, "code"},
		{"blank code", func(i *domain.CreateInput) { i.Code = "\t " }, "code"},
		{"long code", func(i *domain.CreateInput) { i.Code = strings.Repeat("A", 56) }, "code"},
		{"blank title", func(i *domain.CreateInput) { i.Title = " \n" }, "title"},
		{"long unicode title", func(i *domain.CreateInput) { i.Title = strings.Repeat("ط", 56) }, "title"},
		{"null activity", func(i *domain.CreateInput) { i.IsActive.SetNull() }, "is_active"},
		{"null priority", func(i *domain.CreateInput) { i.Priority.SetNull() }, "priority"},
		{"color name", func(i *domain.CreateInput) { i.Color = stringPointer("gold") }, "color"},
		{"invalid hex", func(i *domain.CreateInput) { i.Color = stringPointer("#GGGGGG") }, "color"},
		{"icon scheme", func(i *domain.CreateInput) { i.IconURL = stringPointer("javascript:alert(1)") }, "icon_url"},
		{"icon whitespace", func(i *domain.CreateInput) { i.IconURL = stringPointer("/icons/a b.svg") }, "icon_url"},
		{"long icon URL", func(i *domain.CreateInput) { i.IconURL = stringPointer("/" + strings.Repeat("a", 255)) }, "icon_url"},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := domain.CreateInput{Code: "GOLD_18", Title: "Gold"}
			test.change(&input)
			assertValidationField(t, validation.Create(input), test.field)
		})
	}
	for _, icon := range []string{"/icons/gold.svg", "https://example.test/gold.svg", "http://example.test/gold.svg"} {
		input := domain.CreateInput{Code: "GOLD-18", Title: "ط", IconURL: &icon, Color: stringPointer("#abc")}
		input.IsActive.Set(false)
		input.Priority.Set(-1)
		if err := validation.Create(input); err != nil {
			t.Fatalf("valid values were rejected: %v", err)
		}
	}
	if err := validation.Create(domain.CreateInput{Code: "Case_18", Title: strings.Repeat("ط", 55)}); err != nil {
		t.Fatalf("title length must count Unicode characters: %v", err)
	}
}

func TestPatchValidationKeepsFieldPresence(t *testing.T) {
	for _, test := range []struct {
		changes domain.Changes
		field   string
	}{
		{domain.Changes{}, "changes"},
		{domain.Changes{Title: nullable.NewNullNullable[string]()}, "title"},
		{domain.Changes{Title: nullable.NewNullableWithValue(" ")}, "title"},
		{domain.Changes{IsActive: nullable.NewNullNullable[bool]()}, "is_active"},
		{domain.Changes{Priority: nullable.NewNullNullable[int32]()}, "priority"},
		{domain.Changes{Color: nullable.NewNullableWithValue("invalid")}, "color"},
		{domain.Changes{IconURL: nullable.NewNullableWithValue("file:///secret")}, "icon_url"},
	} {
		assertValidationField(t, validation.Changes(test.changes), test.field)
	}
	changes := domain.Changes{
		IsActive: nullable.NewNullableWithValue(false),
		Priority: nullable.NewNullableWithValue(int32(0)),
		Color:    nullable.NewNullNullable[string](),
		IconURL:  nullable.NewNullNullable[string](),
	}
	if err := validation.Changes(changes); err != nil {
		t.Fatalf("false, zero and explicit clearing must remain valid: %v", err)
	}
}

func stringPointer(value string) *string { return &value }

func assertValidationField(t *testing.T, err error, field string) {
	t.Helper()
	var invalid *domain.ValidationError
	if !errors.Is(err, domain.ErrInvalidInput) || !errors.As(err, &invalid) || invalid.Field != field {
		t.Fatalf("expected validation for %s: %v", field, err)
	}
}
