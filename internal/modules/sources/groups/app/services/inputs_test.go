package services

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/sources/groups/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/sources/groups/domain"
)

func TestInvalidGroupInputsDoNotReachStorage(t *testing.T) {
	ctx := context.Background()
	for _, test := range []struct {
		field string
		call  func() error
	}{
		{"code", func() error {
			_, err := (Single{}).Create(ctx, domain.CreateInput{Code: " \t", Title: "Group"})
			return err
		}},
		{"code", func() error {
			_, err := (Single{}).Create(ctx, domain.CreateInput{Code: strings.Repeat("ط", 56), Title: "Group"})
			return err
		}},
		{"title", func() error { _, err := (Single{}).Create(ctx, domain.CreateInput{Code: "G", Title: " "}); return err }},
		{"title", func() error {
			_, err := (Single{}).Create(ctx, domain.CreateInput{Code: "G", Title: strings.Repeat("ط", 56)})
			return err
		}},
		{"is_active", func() error {
			_, err := (Single{}).Create(ctx, domain.CreateInput{Code: "G", Title: "Group", IsActive: nullable.NewNullNullable[bool]()})
			return err
		}},
		{"id", func() error { _, err := (Single{}).GetByID(ctx, 0); return err }},
		{"code", func() error { _, err := (Single{}).GetByCode(ctx, " "); return err }},
		{"id", func() error { _, err := (Single{}).Delete(ctx, -1); return err }},
		{"changes", func() error { _, err := (Single{}).Update(ctx, 1, domain.Changes{}); return err }},
		{"title", func() error {
			_, err := (Single{}).Update(ctx, 1, domain.Changes{Title: nullable.NewNullNullable[string]()})
			return err
		}},
		{"is_active", func() error {
			_, err := (Single{}).Update(ctx, 1, domain.Changes{IsActive: nullable.NewNullNullable[bool]()})
			return err
		}},
		{"ids", func() error { _, err := (Collection{}).GetByIDs(ctx, []int64{1, 0}); return err }},
		{"codes", func() error { _, err := (Collection{}).GetByCodes(ctx, []string{"G", " "}); return err }},
		{"per_page", func() error { _, err := (Collection{}).List(ctx, domain.ListInput{Page: 1}); return err }},
		{"page", func() error { _, err := (Collection{}).List(ctx, domain.ListInput{Page: 0, PerPage: 1}); return err }},
	} {
		err := test.call()
		var invalid *domain.ValidationError
		if !errors.Is(err, domain.ErrInvalidInput) || !errors.As(err, &invalid) || invalid.Field != test.field || errors.Unwrap(err) == nil {
			t.Fatalf("expected validation with cause for %s: %v", test.field, err)
		}
	}
}

func TestGroupValidationPreservesUnicodeAndFalse(t *testing.T) {
	for _, title := range []string{"ط", strings.Repeat("ط", 55)} {
		if err := validation.Create(domain.CreateInput{
			Code: "Mixed-Code", Title: title, IsActive: nullable.NewNullableWithValue(false),
		}); err != nil {
			t.Fatalf("valid Unicode title or inactive state rejected: %v", err)
		}
	}
	if err := validation.Changes(domain.Changes{IsActive: nullable.NewNullableWithValue(false)}); err != nil {
		t.Fatalf("explicit false must be a valid update: %v", err)
	}
}
