package services

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/sources/extractors/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
)

func createInput() domain.CreateInput {
	return domain.CreateInput{FetcherID: 1, SymbolID: 1, Title: "نگاشت طلا", Code: "GOLD",
		Format: domain.FormatJSON, Fields: domain.Fields{
			Price: &domain.Field{Path: "$.gold.price", OnMissing: domain.MissingError},
			Fee:   &domain.Field{Path: "$.gold.fee", OnMissing: domain.MissingOmit},
		}}
}

func assertInvalidField(t *testing.T, err error, field string) {
	t.Helper()
	var invalid *domain.ValidationError
	if !errors.Is(err, domain.ErrInvalidInput) || !errors.As(err, &invalid) || invalid.Field != field || invalid.Cause == nil {
		t.Fatalf("expected validation and cause for %s: %v", field, err)
	}
	if strings.Contains(err.Error(), "private-test-value") {
		t.Fatal("validation error exposed a configured path")
	}
}

func TestExtractorCreateValidationBeforeStorage(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*domain.CreateInput)
		field  string
	}{
		{"missing fetcher", func(i *domain.CreateInput) { i.FetcherID = 0 }, "fetcher_id"},
		{"missing symbol", func(i *domain.CreateInput) { i.SymbolID = -1 }, "symbol_id"},
		{"blank code", func(i *domain.CreateInput) { i.Code = " \t" }, "code"},
		{"long code", func(i *domain.CreateInput) { i.Code = strings.Repeat("ط", 56) }, "code"},
		{"blank title", func(i *domain.CreateInput) { i.Title = "\n " }, "title"},
		{"long title", func(i *domain.CreateInput) { i.Title = strings.Repeat("ط", 56) }, "title"},
		{"null activity", func(i *domain.CreateInput) { i.IsActive.SetNull() }, "is_active"},
		{"absent format", func(i *domain.CreateInput) { i.Format = "" }, "format"},
		{"unknown format", func(i *domain.CreateInput) { i.Format = "csv" }, "format"},
		{"empty mappings", func(i *domain.CreateInput) { i.Fields = domain.Fields{} }, "fields"},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := createInput()
			test.change(&input)
			// Invalid input must return before touching the absent repository.
			_, err := (Single{}).Create(t.Context(), input)
			assertInvalidField(t, err, test.field)
		})
	}
	input := createInput()
	input.Title, input.Code = strings.Repeat("ط", 55), " Mixed/%+ ? "
	input.IsActive = nullable.NewNullableWithValue(false)
	if err := validation.Create(input); err != nil {
		t.Fatalf("valid exact code, false or Unicode rejected: %v", err)
	}
	input.Title = " "
	var native validator.ValidationErrors
	if err := validation.Create(input); !errors.As(err, &native) {
		t.Fatalf("native validator cause lost: %v", err)
	}
}

func TestExtractorMappingValidationBeforeStorage(t *testing.T) {
	for _, field := range []string{"price", "buy_price", "sell_price", "fee"} {
		for _, test := range []struct {
			format domain.Format
			path   string
			action domain.MissingAction
			suffix string
		}{
			{domain.FormatJSON, " \t", domain.MissingError, ".path"},
			{domain.FormatJSON, "$.gold.price", "", ".on_missing"},
			{domain.FormatJSON, "$.gold.price", "skip", ".on_missing"},
			{domain.FormatJSON, "$.quotes['private-test-value'", domain.MissingError, ".path"},
			{domain.FormatXML, "/quotes/[", domain.MissingError, ".path"},
		} {
			mapping := &domain.Field{Path: test.path, OnMissing: test.action}
			fields := domain.Fields{}
			switch field {
			case "price":
				fields.Price = mapping
			case "buy_price":
				fields.BuyPrice = mapping
			case "sell_price":
				fields.SellPrice = mapping
			case "fee":
				fields.Fee = mapping
			}
			input := createInput()
			input.Format, input.Fields = test.format, fields
			_, err := (Single{}).Create(t.Context(), input)
			assertInvalidField(t, err, "fields."+field+test.suffix)
			_, err = (Single{}).Update(t.Context(), 1, domain.Changes{
				Format: nullable.NewNullableWithValue(test.format), Fields: nullable.NewNullableWithValue(fields),
			})
			assertInvalidField(t, err, "fields."+field+test.suffix)
		}
	}
	for _, test := range []struct {
		format domain.Format
		fields domain.Fields
	}{
		{domain.FormatJSON, domain.Fields{
			BuyPrice:  &domain.Field{Path: "$.quotes[0].buy", OnMissing: domain.MissingMarketClosed},
			SellPrice: &domain.Field{Path: "$.quotes[0].sell", OnMissing: domain.MissingError},
		}},
		{domain.FormatXML, domain.Fields{Price: &domain.Field{Path: "/quotes/gold/@price", OnMissing: domain.MissingError}}},
		{domain.FormatHTML, domain.Fields{Price: &domain.Field{Path: "//td[@data-price]/@data-price", OnMissing: domain.MissingError}}},
		{domain.FormatJSON, domain.Fields{Fee: &domain.Field{Path: "$['gold/18'].fee", OnMissing: domain.MissingOmit}}},
	} {
		input := createInput()
		input.Format, input.Fields = test.format, test.fields
		if err := validation.Create(input); err != nil {
			t.Fatalf("valid mapping with absent optional fields rejected: %v", err)
		}
	}
}

func TestExtractorPatchAndReadValidationBeforeStorage(t *testing.T) {
	for _, test := range []struct {
		changes domain.Changes
		field   string
	}{
		{domain.Changes{}, "changes"},
		{domain.Changes{Title: nullable.NewNullNullable[string]()}, "title"},
		{domain.Changes{Title: nullable.NewNullableWithValue(" ")}, "title"},
		{domain.Changes{IsActive: nullable.NewNullNullable[bool]()}, "is_active"},
		{domain.Changes{Format: nullable.NewNullNullable[domain.Format]()}, "format"},
		{domain.Changes{Fields: nullable.NewNullNullable[domain.Fields]()}, "fields"},
		{domain.Changes{Format: nullable.NewNullableWithValue(domain.FormatXML)}, "fields"},
		{domain.Changes{Fields: nullable.NewNullableWithValue(createInput().Fields)}, "format"},
	} {
		_, err := (Single{}).Update(t.Context(), 1, test.changes)
		assertInvalidField(t, err, test.field)
	}
	if err := validation.Changes(domain.Changes{IsActive: nullable.NewNullableWithValue(false)}); err != nil {
		t.Fatalf("independent activity update rejected: %v", err)
	}
	ctx, invalidParent := context.Background(), int64(0)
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
		{"fetcher_id", func() error { _, err := (Collection{}).GetByFetcherID(ctx, 0); return err }},
		{"fetcher_ids", func() error { _, err := (Collection{}).GetByFetcherIDs(ctx, []int64{1, -1}); return err }},
		{"symbol_id", func() error { _, err := (Collection{}).GetBySymbolID(ctx, 0); return err }},
		{"symbol_ids", func() error { _, err := (Collection{}).GetBySymbolIDs(ctx, []int64{1, -1}); return err }},
		{"per_page", func() error { _, err := (Collection{}).List(ctx, domain.ListInput{Page: 1}); return err }},
		{"page", func() error {
			_, err := (Collection{}).List(ctx, domain.ListInput{Page: math.MaxInt, PerPage: 2})
			return err
		}},
		{"fetcher_id", func() error {
			_, err := (Collection{}).List(ctx, domain.ListInput{Page: 1, PerPage: 1, FetcherID: &invalidParent})
			return err
		}},
		{"symbol_id", func() error {
			_, err := (Collection{}).List(ctx, domain.ListInput{Page: 1, PerPage: 1, SymbolID: &invalidParent})
			return err
		}},
	} {
		assertInvalidField(t, test.call(), test.field)
	}
}
