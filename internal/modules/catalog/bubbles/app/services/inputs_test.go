package services

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/domain"
)

func TestBubbleCreationValidation(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*domain.CreateInput)
		field  string
	}{
		{"blank code", func(i *domain.CreateInput) { i.Code = " \t" }, "code"},
		{"long code", func(i *domain.CreateInput) { i.Code = strings.Repeat("A", 56) }, "code"},
		{"blank title", func(i *domain.CreateInput) { i.Title = "\n " }, "title"},
		{"long title", func(i *domain.CreateInput) { i.Title = strings.Repeat("ط", 56) }, "title"},
		{"null activity", func(i *domain.CreateInput) { i.IsActive.SetNull() }, "is_active"},
		{"null priority", func(i *domain.CreateInput) { i.Priority.SetNull() }, "priority"},
		{"invalid color", func(i *domain.CreateInput) { i.Color = stringPointer("#GGGGGG") }, "color"},
		{"color name", func(i *domain.CreateInput) { i.Color = stringPointer("gold") }, "color"},
		{"invalid icon scheme", func(i *domain.CreateInput) { i.IconURL = stringPointer("file:///private") }, "icon_url"},
		{"icon whitespace", func(i *domain.CreateInput) { i.IconURL = stringPointer("/icons/a b.svg") }, "icon_url"},
		{"long icon", func(i *domain.CreateInput) { i.IconURL = stringPointer("/" + strings.Repeat("a", 255)) }, "icon_url"},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := domain.CreateInput{Code: "GOLD", Title: "Bubble"}
			test.change(&input)
			// A rejected input must return before touching the absent repository.
			_, err := (Single{}).Create(context.Background(), input)
			assertValidationField(t, err, test.field)
		})
	}
	for _, icon := range []string{"/icons/bubble.svg", "https://example.test/bubble.svg", "http://example.test/bubble.svg"} {
		input := domain.CreateInput{
			Code: "Case-18", Title: strings.Repeat("ط", 55), IconURL: &icon, Color: stringPointer("#abc"),
			IsActive: nullable.NewNullableWithValue(false), Priority: nullable.NewNullableWithValue(int32(-1)),
		}
		if err := validation.Create(input); err != nil {
			t.Fatalf("valid field values or Unicode length were rejected: %v", err)
		}
	}
	if err := validation.Create(domain.CreateInput{Code: "gold", Title: "ط"}); err != nil {
		t.Fatalf("one-character title should be valid: %v", err)
	}
}

func TestBubblePatchValidation(t *testing.T) {
	for _, test := range []struct {
		changes domain.Changes
		field   string
	}{
		{domain.Changes{}, "changes"},
		{domain.Changes{Title: nullable.NewNullNullable[string]()}, "title"},
		{domain.Changes{Title: nullable.NewNullableWithValue(" ")}, "title"},
		{domain.Changes{Title: nullable.NewNullableWithValue(strings.Repeat("ط", 56))}, "title"},
		{domain.Changes{IsActive: nullable.NewNullNullable[bool]()}, "is_active"},
		{domain.Changes{Priority: nullable.NewNullNullable[int32]()}, "priority"},
		{domain.Changes{Color: nullable.NewNullableWithValue("invalid")}, "color"},
		{domain.Changes{IconURL: nullable.NewNullableWithValue("javascript:alert(1)")}, "icon_url"},
	} {
		_, err := (Single{}).Update(context.Background(), 1, test.changes)
		assertValidationField(t, err, test.field)
	}
	if err := validation.Changes(domain.Changes{
		IsActive: nullable.NewNullableWithValue(false), Priority: nullable.NewNullableWithValue(int32(0)),
		Color: nullable.NewNullNullable[string](), IconURL: nullable.NewNullNullable[string](),
	}); err != nil {
		t.Fatalf("false, zero and explicit clearing must remain valid: %v", err)
	}
}

func TestBubbleReadsAndDeletesRejectInvalidInputBeforeStorage(t *testing.T) {
	ctx := context.Background()
	for _, test := range []struct {
		field string
		call  func() error
	}{
		{"id", func() error { _, err := (Single{}).GetByID(ctx, 0); return err }},
		{"code", func() error { _, err := (Single{}).GetByCode(ctx, " "); return err }},
		{"id", func() error { _, err := (Single{}).Update(ctx, -1, domain.Changes{}); return err }},
		{"id", func() error { _, err := (Single{}).Delete(ctx, 0); return err }},
		{"ids", func() error { _, err := (Collection{}).GetByIDs(ctx, []int64{1, 0}); return err }},
		{"codes", func() error { _, err := (Collection{}).GetByCodes(ctx, []string{"GOLD", " "}); return err }},
		{"per_page", func() error { _, err := (Collection{}).List(ctx, domain.ListInput{Page: 1}); return err }},
		{"page", func() error { _, err := (Collection{}).List(ctx, domain.ListInput{Page: 0, PerPage: 1}); return err }},
	} {
		assertValidationField(t, test.call(), test.field)
	}
}

func stringPointer(value string) *string { return &value }

func assertValidationField(t *testing.T, err error, field string) {
	t.Helper()
	var invalid *domain.ValidationError
	if !errors.Is(err, domain.ErrInvalidInput) || !errors.As(err, &invalid) || invalid.Field != field || errors.Unwrap(err) == nil {
		t.Fatalf("expected validation and its cause for %s: %v", field, err)
	}
}
