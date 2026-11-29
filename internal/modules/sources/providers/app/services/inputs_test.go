package services

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
)

func TestProviderCreateValidationBeforeStorage(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*domain.CreateInput)
		field  string
	}{
		{"missing group", func(i *domain.CreateInput) { i.GroupID = 0 }, "group_id"},
		{"negative group", func(i *domain.CreateInput) { i.GroupID = -1 }, "group_id"},
		{"blank code", func(i *domain.CreateInput) { i.Code = " \t" }, "code"},
		{"long code", func(i *domain.CreateInput) { i.Code = strings.Repeat("A", 56) }, "code"},
		{"blank title", func(i *domain.CreateInput) { i.Title = "\n " }, "title"},
		{"long title", func(i *domain.CreateInput) { i.Title = strings.Repeat("ط", 56) }, "title"},
		{"null activity", func(i *domain.CreateInput) { i.IsActive.SetNull() }, "is_active"},
		{"relative website", func(i *domain.CreateInput) { i.WebsiteURL = textPointer("/source") }, "website_url"},
		{"website scheme", func(i *domain.CreateInput) { i.WebsiteURL = textPointer("ftp://example.test") }, "website_url"},
		{"website whitespace", func(i *domain.CreateInput) { i.WebsiteURL = textPointer("https://example.test/a b") }, "website_url"},
		{"empty website", func(i *domain.CreateInput) { i.WebsiteURL = textPointer("") }, "website_url"},
		{"long website", func(i *domain.CreateInput) {
			i.WebsiteURL = textPointer("https://example.test/" + strings.Repeat("a", 255))
		}, "website_url"},
		{"invalid color", func(i *domain.CreateInput) { i.Color = textPointer("#GGGGGG") }, "color"},
		{"empty color", func(i *domain.CreateInput) { i.Color = textPointer("") }, "color"},
		{"icon scheme", func(i *domain.CreateInput) { i.IconURL = textPointer("file:///private") }, "icon_url"},
		{"icon whitespace", func(i *domain.CreateInput) { i.IconURL = textPointer("/icons/a b.svg") }, "icon_url"},
		{"empty icon", func(i *domain.CreateInput) { i.IconURL = textPointer("") }, "icon_url"},
		{"long icon", func(i *domain.CreateInput) { i.IconURL = textPointer("/" + strings.Repeat("a", 255)) }, "icon_url"},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := domain.CreateInput{GroupID: 1, Code: "SOURCE", Title: "Source"}
			test.change(&input)
			// Invalid input must return before touching the absent repository.
			_, err := (Single{}).Create(context.Background(), input)
			assertValidationField(t, err, test.field)
		})
	}
	for _, icon := range []string{"/icons/union.svg", "https://example.test/icon.svg", "http://example.test/icon.svg"} {
		input := domain.CreateInput{GroupID: 1, Code: strings.Repeat("ط", 55), Title: strings.Repeat("ط", 55),
			IsActive: nullable.NewNullableWithValue(false), WebsiteURL: textPointer("https://example.test"),
			Color: textPointer("#abc"), IconURL: &icon}
		if err := validation.Create(input); err != nil {
			t.Fatalf("valid values or Unicode length rejected: %v", err)
		}
	}
}

func TestProviderPatchValidation(t *testing.T) {
	for _, test := range []struct {
		changes domain.Changes
		field   string
	}{
		{domain.Changes{}, "changes"},
		{domain.Changes{GroupID: nullable.NewNullNullable[int64]()}, "group_id"},
		{domain.Changes{GroupID: nullable.NewNullableWithValue(int64(0))}, "group_id"},
		{domain.Changes{Title: nullable.NewNullNullable[string]()}, "title"},
		{domain.Changes{Title: nullable.NewNullableWithValue(" ")}, "title"},
		{domain.Changes{Title: nullable.NewNullableWithValue(strings.Repeat("ط", 56))}, "title"},
		{domain.Changes{IsActive: nullable.NewNullNullable[bool]()}, "is_active"},
		{domain.Changes{WebsiteURL: nullable.NewNullableWithValue("/relative")}, "website_url"},
		{domain.Changes{WebsiteURL: nullable.NewNullableWithValue("")}, "website_url"},
		{domain.Changes{Color: nullable.NewNullableWithValue("gold")}, "color"},
		{domain.Changes{IconURL: nullable.NewNullableWithValue("javascript:alert(1)")}, "icon_url"},
	} {
		_, err := (Single{}).Update(context.Background(), 1, test.changes)
		assertValidationField(t, err, test.field)
	}
	for _, changes := range []domain.Changes{
		{GroupID: nullable.NewNullableWithValue(int64(2))},
		{IsActive: nullable.NewNullableWithValue(false)},
		{WebsiteURL: nullable.NewNullNullable[string]()},
		{Color: nullable.NewNullNullable[string](), IconURL: nullable.NewNullNullable[string]()},
		{WebsiteURL: nullable.NewNullableWithValue("http://example.test"),
			IconURL: nullable.NewNullableWithValue("/icons/a.svg"), Color: nullable.NewNullableWithValue("#123456")},
	} {
		if err := validation.Changes(changes); err != nil {
			t.Fatalf("valid patch or clearing rejected: %v", err)
		}
	}
}

func TestProviderReadValidationBeforeStorage(t *testing.T) {
	ctx := context.Background()
	invalidGroupID := int64(0)
	for _, test := range []struct {
		field string
		call  func() error
	}{
		{"id", func() error { _, err := (Single{}).GetByID(ctx, 0); return err }},
		{"code", func() error { _, err := (Single{}).GetByCode(ctx, " "); return err }},
		{"id", func() error { _, err := (Single{}).Update(ctx, -1, domain.Changes{}); return err }},
		{"id", func() error { _, err := (Single{}).Delete(ctx, 0); return err }},
		{"ids", func() error { _, err := (Collection{}).GetByIDs(ctx, []int64{1, 0}); return err }},
		{"codes", func() error { _, err := (Collection{}).GetByCodes(ctx, []string{"SOURCE", " "}); return err }},
		{"group_id", func() error { _, err := (Collection{}).GetByGroupID(ctx, 0); return err }},
		{"group_ids", func() error { _, err := (Collection{}).GetByGroupIDs(ctx, []int64{1, -1}); return err }},
		{"per_page", func() error { _, err := (Collection{}).List(ctx, domain.ListInput{Page: 1}); return err }},
		{"per_page", func() error { _, err := (Collection{}).List(ctx, domain.ListInput{Page: 1, PerPage: -1}); return err }},
		{"page", func() error { _, err := (Collection{}).List(ctx, domain.ListInput{Page: 0, PerPage: 1}); return err }},
		{"page", func() error {
			_, err := (Collection{}).List(ctx, domain.ListInput{Page: math.MaxInt, PerPage: 2})
			return err
		}},
		{"group_id", func() error {
			_, err := (Collection{}).List(ctx, domain.ListInput{Page: 1, PerPage: 1, GroupID: &invalidGroupID})
			return err
		}},
	} {
		assertValidationField(t, test.call(), test.field)
	}
}

func textPointer(value string) *string { return &value }

func assertValidationField(t *testing.T, err error, field string) {
	t.Helper()
	var invalid *domain.ValidationError
	if !errors.Is(err, domain.ErrInvalidInput) || !errors.As(err, &invalid) || invalid.Field != field || errors.Unwrap(err) == nil {
		t.Fatalf("expected validation and its cause for %s: %v", field, err)
	}
}
