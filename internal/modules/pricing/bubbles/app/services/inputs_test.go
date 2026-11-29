package services_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/go-playground/validator/v10"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
)

func TestBubblePricingServicesRejectInvalidSelectionsBeforeIO(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*domain.Configuration)
		field  string
	}{
		{"empty symbol", func(v *domain.Configuration) { v.SymbolCodes = []string{""} }, "symbol_codes"},
		{"blank symbol", func(v *domain.Configuration) { v.SymbolCodes = []string{" \t"} }, "symbol_codes"},
		{"long symbol", func(v *domain.Configuration) { v.SymbolCodes = []string{strings.Repeat("ط", 56)} }, "symbol_codes"},
		{"duplicate symbol", func(v *domain.Configuration) { v.SymbolCodes = []string{"XAU", "XAU"} }, "symbol_codes"},
		{"aggregation", func(v *domain.Configuration) { v.Aggregation = "other" }, "aggregation"},
		{"blank group", func(v *domain.Configuration) { v.GroupPriorities[0].GroupCode = " " }, "group_priorities[0].group_code"},
		{"long group", func(v *domain.Configuration) { v.GroupPriorities[0].GroupCode = strings.Repeat("ط", 56) }, "group_priorities[0].group_code"},
		{"duplicate group", func(v *domain.Configuration) { v.GroupPriorities = append(v.GroupPriorities, v.GroupPriorities[0]) }, "group_priorities[1].group_code"},
		{"negative priority", func(v *domain.Configuration) { v.GroupPriorities[0].Priority = -1 }, "group_priorities[0].priority"},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := domain.Configuration{SymbolCodes: []string{"XAU"}, Aggregation: settingsdomain.AggregationMedian,
				GroupPriorities: []settingsdomain.GroupPriority{{GroupCode: "WORLD", Priority: 0}}}
			test.change(&input)
			// No dependencies are supplied: invalid declarations must stop before I/O.
			_, err := (services.Single{}).Save(context.Background(), "GOLD", input)
			var invalid *domain.ValidationError
			if !errors.Is(err, domain.ErrInvalidInput) || !errors.As(err, &invalid) || invalid.Field != test.field || errors.Unwrap(invalid) == nil {
				t.Fatal("invalid selection accepted or cause lost", err)
			}
		})
	}
}

func TestBubblePricingServicesValidateExactCodeBoundsBeforeIO(t *testing.T) {
	for _, code := range []string{"", " \t", strings.Repeat("ط", 56)} {
		single := services.Single{}
		if _, err := single.Save(t.Context(), code, domain.Configuration{}); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatal("save accepted invalid code", err)
		}
		if _, err := single.GetByCode(t.Context(), code); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatal("read accepted invalid code", err)
		}
		if _, err := single.Delete(t.Context(), code); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatal("delete accepted invalid code", err)
		}
		if _, err := (services.Collection{}).GetByCodes(t.Context(), []string{"GOLD", code}); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatal("set read accepted invalid code", err)
		}
	}
	_, err := (services.Single{}).GetByCode(t.Context(), " ")
	var native validator.ValidationErrors
	if !errors.As(err, &native) {
		t.Fatal("native validation cause lost", err)
	}
}
