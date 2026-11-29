package services

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
)

func TestSymbolCreateRejectsInvalidInputBeforeStorage(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*domain.CreateInput)
		field  string
	}{
		{"missing asset", func(i *domain.CreateInput) { i.AssetID = 0 }, "asset_id"},
		{"negative asset", func(i *domain.CreateInput) { i.AssetID = -1 }, "asset_id"},
		{"blank code", func(i *domain.CreateInput) { i.Code = " \t" }, "code"},
		{"long code", func(i *domain.CreateInput) { i.Code = strings.Repeat("A", 56) }, "code"},
		{"blank title", func(i *domain.CreateInput) { i.Title = "\n " }, "title"},
		{"long title", func(i *domain.CreateInput) { i.Title = strings.Repeat("ط", 56) }, "title"},
		{"missing currency", func(i *domain.CreateInput) { i.Currency = "" }, "currency"},
		{"unsupported currency", func(i *domain.CreateInput) { i.Currency = "unknown" }, "currency"},
		{"null activity", func(i *domain.CreateInput) { i.IsActive.SetNull() }, "is_active"},
		{"null priority", func(i *domain.CreateInput) { i.Priority.SetNull() }, "priority"},
		{"invalid color", func(i *domain.CreateInput) { i.Color = stringPointer("#GGGGGG") }, "color"},
		{"icon scheme", func(i *domain.CreateInput) { i.IconURL = stringPointer("file:///private") }, "icon_url"},
		{"icon whitespace", func(i *domain.CreateInput) { i.IconURL = stringPointer("/icons/a b.svg") }, "icon_url"},
		{"long icon", func(i *domain.CreateInput) { i.IconURL = stringPointer("/" + strings.Repeat("a", 255)) }, "icon_url"},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := domain.CreateInput{AssetID: 1, Code: "GOLD", Title: "Gold", Currency: domain.CurrencyRial}
			test.change(&input)
			// An invalid input must return before touching the absent repository.
			_, err := (Single{}).Create(context.Background(), input)
			assertValidationField(t, err, test.field)
		})
	}
	for _, currency := range []domain.Currency{domain.CurrencyRial, domain.CurrencyUSD} {
		for _, icon := range []string{"/icons/gold.svg", "https://example.test/gold.svg", "http://example.test/gold.svg"} {
			input := domain.CreateInput{
				AssetID: 1, Code: "Case-18", Title: strings.Repeat("ط", 55), Currency: currency,
				Description: stringPointer(""), Color: stringPointer("#abc"), IconURL: &icon,
				IsActive: nullable.NewNullableWithValue(false), Priority: nullable.NewNullableWithValue(int32(-1)),
			}
			if err := validation.Create(input); err != nil {
				t.Fatalf("valid values or Unicode length rejected: %v", err)
			}
		}
	}
}

func TestSymbolPatchValidationPreservesPresence(t *testing.T) {
	for _, test := range []struct {
		changes domain.Changes
		field   string
	}{
		{domain.Changes{}, "changes"},
		{domain.Changes{Title: nullable.NewNullNullable[string]()}, "title"},
		{domain.Changes{Title: nullable.NewNullableWithValue(" ")}, "title"},
		{domain.Changes{Title: nullable.NewNullableWithValue(strings.Repeat("ط", 56))}, "title"},
		{domain.Changes{Currency: nullable.NewNullNullable[domain.Currency]()}, "currency"},
		{domain.Changes{Currency: nullable.NewNullableWithValue(domain.Currency("unknown"))}, "currency"},
		{domain.Changes{IsActive: nullable.NewNullNullable[bool]()}, "is_active"},
		{domain.Changes{Priority: nullable.NewNullNullable[int32]()}, "priority"},
		{domain.Changes{Color: nullable.NewNullableWithValue("gold")}, "color"},
		{domain.Changes{IconURL: nullable.NewNullableWithValue("javascript:alert(1)")}, "icon_url"},
	} {
		_, err := (Single{}).Update(context.Background(), 1, test.changes)
		assertValidationField(t, err, test.field)
	}
	for _, changes := range []domain.Changes{
		{Description: nullable.NewNullableWithValue("")},
		{Description: nullable.NewNullNullable[string]()},
		{Currency: nullable.NewNullableWithValue(domain.CurrencyUSD)},
		{IsActive: nullable.NewNullableWithValue(false), Priority: nullable.NewNullableWithValue(int32(0)),
			Color: nullable.NewNullNullable[string](), IconURL: nullable.NewNullNullable[string]()},
	} {
		if err := validation.Changes(changes); err != nil {
			t.Fatalf("valid patch values, clearing or presence rejected: %v", err)
		}
	}
}

func TestSymbolReadAndDeleteValidationBeforeStorage(t *testing.T) {
	ctx := context.Background()
	invalidAssetID := int64(0)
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
		{"asset_id", func() error { _, err := (Collection{}).GetByAssetID(ctx, 0); return err }},
		{"asset_ids", func() error { _, err := (Collection{}).GetByAssetIDs(ctx, []int64{1, -1}); return err }},
		{"per_page", func() error { _, err := (Collection{}).List(ctx, domain.ListInput{Page: 1}); return err }},
		{"page", func() error { _, err := (Collection{}).List(ctx, domain.ListInput{Page: 0, PerPage: 1}); return err }},
		{"asset_id", func() error {
			_, err := (Collection{}).List(ctx, domain.ListInput{Page: 1, PerPage: 1, AssetID: &invalidAssetID})
			return err
		}},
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
