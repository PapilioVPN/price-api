package calculation_test

import (
	"encoding/json"
	"math"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	pricedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/app/calculation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	"github.com/PapilioVPN/price-api/internal/shared/money"
)

func configuration() domain.ExecutionConfiguration {
	return domain.ExecutionConfiguration{AssetID: 2, Configuration: domain.Derivation{AssetCode: "MAZANE18", SourceAssetCode: "GOLD18",
		Multiplier: "4.331802", Divisor: "1", RoundingIncrement: 1000, CreatedAt: time.Unix(3, 0).UTC(), UpdatedAt: time.Unix(4, 0).UTC()}}
}

func source() pricedomain.Result {
	return pricedomain.Result{RunID: "source-run", AssetID: 1, AssetCode: "GOLD18", Currency: "rial", Status: pricedomain.StatusSuccess,
		CalculatedAt: time.Unix(2, 0).UTC(), ObservedAt: time.Unix(1, 0).UTC(),
		Amounts: money.Amounts{Price: new(int64(10000000)), BuyPrice: new(int64(0)), SellPrice: new(int64(12000000)), Fee: new(int64(-1000))},
		Decisions: []pricedomain.QuoteDecision{{Reason: pricedomain.ReasonSelected,
			Quote: enginedomain.Quote{Fields: enginedomain.Fields{Price: &enginedomain.FieldResult{Raw: json.RawMessage(`10000000.99`)}}}}}}
}

func TestDerivationCalculatesConfiguredUnitsAndPreservesProvenance(t *testing.T) {
	for _, test := range []struct {
		name, code, base, multiplier, divisor string
		price, increment, want                int64
	}{
		{"mazane18", "MAZANE18", "GOLD18", "4.331802", "1", 10000000, 1000, 43318000},
		{"mazane24", "MAZANE24", "GOLD24", "4.331802", "1", 12000000, 1000, 51982000},
		{"division", "GRAM", "MAZANE", "1", "4.331802", 43318020, 1, 10000000},
		{"round at end", "DEST", "BASE", "3", "2", 5, 1, 8},
		{"exact integer", "DEST", "BASE", "1", "1", 9007199254740993, 1, 9007199254740993},
		{"exact factor", "DEST", "BASE", "1.0000000000000001", "1", 9007199254740993, 1, 9007199254740994},
		{"maximum", "DEST", "BASE", "1", "1", math.MaxInt64, 1, math.MaxInt64},
		{"zero", "DEST", "BASE", "1", "1", 0, 1000, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg, original := configuration(), source()
			cfg.Configuration.AssetCode, cfg.Configuration.SourceAssetCode = test.code, test.base
			cfg.Configuration.Multiplier, cfg.Configuration.Divisor, cfg.Configuration.RoundingIncrement = test.multiplier, test.divisor, test.increment
			original.AssetCode, original.Amounts.Price = test.base, &test.price
			original.Amounts.SellPrice, original.Amounts.Fee = nil, nil
			before, _ := json.Marshal(original)
			at := time.Unix(10000, 0).UTC()
			got := calculation.Calculate("derived-run", at, cfg, &original)
			if got.Status != pricedomain.StatusSuccess || got.Error != nil || got.Amounts.Price == nil || *got.Amounts.Price != test.want ||
				got.AssetID != cfg.AssetID || got.AssetCode != test.code || got.RunID != "derived-run" || !got.CalculatedAt.Equal(at) ||
				got.Currency != original.Currency || !got.ObservedAt.Equal(original.ObservedAt) || len(got.Decisions) != 0 ||
				!reflect.DeepEqual(got.Derivation.Configuration, cfg.Configuration) || !reflect.DeepEqual(got.Derivation.Source, &original) {
				t.Fatal("calculation or full trace", got)
			}
			after, _ := json.Marshal(original)
			if string(after) != string(before) || got.Amounts.Price == original.Amounts.Price {
				t.Fatal("source mutated or output aliases source")
			}
		})
	}
}

func TestDerivationKeepsIndependentFieldsAndCurrency(t *testing.T) {
	cfg, original := configuration(), source()
	got := calculation.Calculate("run", time.Now(), cfg, &original)
	if *got.Amounts.BuyPrice != 0 || *got.Amounts.SellPrice != 51982000 || *got.Amounts.Fee != -4000 {
		t.Fatal("buy, sell or fee lost", got.Amounts)
	}
	original.Amounts.Price, original.Amounts.Fee, original.Currency = nil, nil, "usd"
	got = calculation.Calculate("run", time.Now(), cfg, &original)
	if got.Status != pricedomain.StatusSuccess || got.Amounts.Price != nil || got.Amounts.Fee != nil || got.Currency != "usd" ||
		*got.Amounts.BuyPrice != 0 || *got.Amounts.SellPrice != 51982000 {
		t.Fatal("absent price substituted or currency denomination changed", got)
	}
}

func TestDerivationUnavailableAndInvalidInputsKeepTraceWithoutAmounts(t *testing.T) {
	for _, test := range []struct {
		name, kind string
		change     func(*domain.ExecutionConfiguration, **pricedomain.Result)
		status     pricedomain.Status
	}{
		{"missing source", "source_price_unavailable", func(_ *domain.ExecutionConfiguration, s **pricedomain.Result) { *s = nil }, pricedomain.StatusUnavailable},
		{"wrong source code", "source_price_unavailable", func(_ *domain.ExecutionConfiguration, s **pricedomain.Result) { (*s).AssetCode = "OTHER" }, pricedomain.StatusUnavailable},
		{"failed source", "source_price_unavailable", func(_ *domain.ExecutionConfiguration, s **pricedomain.Result) { (*s).Status = pricedomain.StatusError }, pricedomain.StatusUnavailable},
		{"fee only", "source_price_unavailable", func(_ *domain.ExecutionConfiguration, s **pricedomain.Result) {
			(*s).Amounts = money.Amounts{Fee: new(int64(10))}
		}, pricedomain.StatusUnavailable},
		{"currency", "invalid_source_currency", func(_ *domain.ExecutionConfiguration, s **pricedomain.Result) { (*s).Currency = "unknown" }, pricedomain.StatusError},
		{"identity", "invalid_configuration", func(c *domain.ExecutionConfiguration, _ **pricedomain.Result) { c.AssetID = 0 }, pricedomain.StatusError},
		{"self reference", "invalid_configuration", func(c *domain.ExecutionConfiguration, _ **pricedomain.Result) {
			c.Configuration.SourceAssetCode = c.Configuration.AssetCode
		}, pricedomain.StatusError},
		{"bad multiplier", "invalid_configuration", func(c *domain.ExecutionConfiguration, _ **pricedomain.Result) {
			c.Configuration.Multiplier = "price * 2"
		}, pricedomain.StatusError},
		{"negative multiplier", "invalid_configuration", func(c *domain.ExecutionConfiguration, _ **pricedomain.Result) { c.Configuration.Multiplier = "-1" }, pricedomain.StatusError},
		{"zero divisor", "invalid_configuration", func(c *domain.ExecutionConfiguration, _ **pricedomain.Result) { c.Configuration.Divisor = "0" }, pricedomain.StatusError},
		{"increment", "invalid_configuration", func(c *domain.ExecutionConfiguration, _ **pricedomain.Result) { c.Configuration.RoundingIncrement = 0 }, pricedomain.StatusError},
		{"late overflow", "amount_overflow", func(c *domain.ExecutionConfiguration, s **pricedomain.Result) {
			c.Configuration.Multiplier = "2"
			(*s).Amounts.Fee = new(int64(math.MaxInt64))
		}, pricedomain.StatusError},
	} {
		t.Run(test.name, func(t *testing.T) {
			cfg, original := configuration(), source()
			cached := &original
			test.change(&cfg, &cached)
			got := calculation.Calculate("failed-run", time.Now(), cfg, cached)
			if got.Status != test.status || got.Error == nil || got.Error.Kind != test.kind || !reflect.DeepEqual(got.Amounts, money.Amounts{}) ||
				got.Derivation == nil || !reflect.DeepEqual(got.Derivation.Source, cached) || !reflect.DeepEqual(got.Derivation.Configuration, cfg.Configuration) {
				t.Fatal("failure lost inputs or exposed partial amounts", got)
			}
			if test.kind == "amount_overflow" && !strings.Contains(got.Error.Message, "fee") {
				t.Fatal("overflow field lost", got.Error)
			}
		})
	}
}

func TestDerivationPreservesChainsAndRejectsCircularProvenance(t *testing.T) {
	cfg, original := configuration(), source()
	first := calculation.Calculate("first", time.Now(), cfg, &original)
	next := cfg
	next.Configuration.AssetCode, next.Configuration.SourceAssetCode = "SECOND", first.AssetCode
	next.Configuration.Multiplier, next.Configuration.RoundingIncrement = "2", 1
	second := calculation.Calculate("second", time.Now(), next, &first)
	if second.Status != pricedomain.StatusSuccess || *second.Amounts.Price != 86636000 ||
		!reflect.DeepEqual(second.Derivation.Source.Derivation.Source, &original) {
		t.Fatal("dependency snapshot was lost", second)
	}
	next.Configuration.AssetCode, next.Configuration.SourceAssetCode = original.AssetCode, second.AssetCode
	got := calculation.Calculate("circular", time.Now(), next, &second)
	if got.Status != pricedomain.StatusError || got.Error == nil || got.Error.Kind != "circular_dependency" {
		t.Fatal("destination's previous price was reused through a dependency", got)
	}
	var group sync.WaitGroup
	for range 20 {
		group.Go(func() {
			if result := calculation.Calculate("parallel", time.Now(), cfg, &original); result.Status != pricedomain.StatusSuccess || *result.Amounts.Price != 43318000 {
				t.Error("shared immutable inputs changed", result)
			}
		})
	}
	group.Wait()
}
