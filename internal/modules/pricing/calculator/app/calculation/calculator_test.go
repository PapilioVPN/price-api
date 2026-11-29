package calculation_test

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/calculation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	conversiondomain "github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	"github.com/PapilioVPN/price-api/internal/shared/money"
)

func field(n int64) *enginedomain.FieldResult {
	return &enginedomain.FieldResult{Status: enginedomain.FieldAvailable, Value: &n, Raw: json.RawMessage(`"original"`)}
}
func fixture() (domain.Configuration, map[string][]enginedomain.Quote, map[string]domain.Result) {
	cfg := domain.Configuration{AssetID: 1, AssetCode: "metal", Aggregation: settingsdomain.AggregationMean,
		GroupPriorities: []settingsdomain.GroupPriority{{GroupCode: "local", Priority: 1}, {GroupCode: "world", Priority: 2}}}
	for i, code := range []string{"grams", "ounces"} {
		currency, divisor, rate, group := "rial", "1", "", "local"
		if i == 1 {
			currency, divisor, rate, group = "usd", "2", "dollar", "world"
		}
		cfg.Symbols = append(cfg.Symbols, domain.SymbolConfiguration{Code: code, Currency: symboldomain.Currency(currency),
			Conversion: &conversiondomain.Conversion{SymbolCode: code, AssetCode: cfg.AssetCode, FromCurrency: symboldomain.Currency(currency), ToCurrency: "rial", Multiplier: "1", Divisor: divisor, ExchangeRateCode: rate, RoundingIncrement: 1},
			Extractors: []domain.ExtractorIdentity{{ExtractorCode: code, FetcherCode: "request", ProviderCode: "supplier", GroupCode: group}}})
	}
	quotes := map[string][]enginedomain.Quote{}
	for _, symbol := range cfg.Symbols {
		identity := symbol.Extractors[0]
		quotes[symbol.Code] = []enginedomain.Quote{{RunID: "source", SymbolCode: symbol.Code, Currency: symbol.Currency,
			ExtractorCode: identity.ExtractorCode, FetcherCode: identity.FetcherCode, ProviderCode: identity.ProviderCode, GroupCode: identity.GroupCode,
			Status: enginedomain.ExtractorSuccess, ObservedAt: time.Unix(1, 0).UTC(), Fields: enginedomain.Fields{Price: field(101), BuyPrice: field(0), SellPrice: field(103), Fee: field(-1)}}}
	}
	rate := int64(100000)
	prices := map[string]domain.Result{"dollar": {AssetCode: "dollar", Status: domain.StatusSuccess, Currency: "rial", Amounts: money.Amounts{Price: &rate}, ObservedAt: time.Unix(2, 0).UTC()}}
	return cfg, quotes, prices
}

func TestCalculationNormalizesBeforeVotingAndKeepsTrace(t *testing.T) {
	cfg, quotes, prices := fixture()
	cfg.GroupPriorities = []settingsdomain.GroupPriority{{GroupCode: "world"}}
	first := quotes["ounces"][0]
	second := first
	second.ProviderCode, second.ExtractorCode = "other", "other"
	second.Fields.Price = field(102)
	cfg.Symbols[1].Extractors = append(cfg.Symbols[1].Extractors, domain.ExtractorIdentity{ExtractorCode: "other", FetcherCode: "request", ProviderCode: "other", GroupCode: "world"})
	quotes["ounces"] = append(quotes["ounces"], second)
	before, _ := json.Marshal(quotes)
	got := calculation.Calculate("pricing", time.Unix(3, 0).UTC(), cfg, quotes, prices)
	// Each cent price is converted using rials/dollar and the explicit unit ratio
	// before aggregation: mean(50500,51000)=50750, rather than rounding cents first.
	if got.Status != domain.StatusSuccess || got.Amounts.Price == nil || *got.Amounts.Price != 50750 ||
		*got.Amounts.BuyPrice != 0 || *got.Amounts.SellPrice != 51500 || *got.Amounts.Fee != -500 || got.Currency != "rial" {
		t.Fatalf("normalization: %+v", got)
	}
	if got.Decisions[0].Reason != domain.ReasonGroupNotSelected || !reflect.DeepEqual(got.Decisions[1].Quote, first) ||
		got.Decisions[1].Conversion.Input.Amounts.Price == nil || *got.Decisions[1].Conversion.Input.Amounts.Price != 101 ||
		got.Decisions[1].Conversion.Trace.ExchangeRate.Price != 100000 || got.Decisions[1].ConversionPolicy.Divisor != "2" {
		t.Fatal("raw input, policy, conversion or selected rate was lost")
	}
	after, _ := json.Marshal(quotes)
	if string(before) != string(after) {
		t.Fatal("calculation mutated cached source data")
	}
	changed := prices["dollar"]
	n := int64(200000)
	changed.Amounts.Price = &n
	prices["dollar"] = changed
	next := calculation.Calculate("next", time.Now(), cfg, quotes, prices)
	if *next.Amounts.Price != 101500 || *got.Amounts.Price != 50750 {
		t.Fatal("exchange rate was reused from a previous calculation")
	}
}

func TestCalculationFallbackAndNewestProviderAcrossSymbols(t *testing.T) {
	cfg, quotes, prices := fixture()
	// Both source symbols now normalize to the same group and unit. A provider
	// still gets one vote across its independent fetchers/symbol mappings.
	cfg.Symbols[1].Extractors[0].GroupCode = "local"
	quotes["ounces"][0].GroupCode = "local"
	quotes["ounces"][0].ObservedAt = time.Unix(5, 0)
	got := calculation.Calculate("run", time.Now(), cfg, quotes, prices)
	if got.Status != domain.StatusSuccess || *got.Amounts.Price != 50500 || got.Decisions[0].Reason != domain.ReasonSuperseded || got.Decisions[1].Reason != domain.ReasonSelected {
		t.Fatalf("one provider voted twice: %+v", got)
	}
	cfg, quotes, prices = fixture()
	quotes["grams"][0].Status = enginedomain.ExtractorMarketClosed
	got = calculation.Calculate("run", time.Now(), cfg, quotes, prices)
	if got.GroupCode != "world" || *got.Amounts.Price != 50500 || got.Decisions[0].Reason != domain.ReasonMarketClosed {
		t.Fatal("closed group blocked fallback")
	}
}

func TestCalculationUnavailableInputsAreExplained(t *testing.T) {
	tests := []struct {
		name, kind string
		change     func(*domain.Configuration, map[string][]enginedomain.Quote, map[string]domain.Result)
	}{
		{"missing rate", "exchange_rate_unavailable", func(_ *domain.Configuration, _ map[string][]enginedomain.Quote, p map[string]domain.Result) {
			delete(p, "dollar")
		}},
		{"bad rate currency", "exchange_rate_unavailable", func(_ *domain.Configuration, _ map[string][]enginedomain.Quote, p map[string]domain.Result) {
			v := p["dollar"]
			v.Currency = "usd"
			p["dollar"] = v
		}},
		{"missing conversion", "missing_conversion", func(c *domain.Configuration, _ map[string][]enginedomain.Quote, _ map[string]domain.Result) {
			c.Symbols[1].Conversion = nil
		}},
		{"changed conversion context", "invalid_conversion", func(c *domain.Configuration, _ map[string][]enginedomain.Quote, _ map[string]domain.Result) {
			c.Symbols[1].Conversion.AssetCode = "other"
		}},
		{"overflow", "amount_overflow", func(_ *domain.Configuration, q map[string][]enginedomain.Quote, _ map[string]domain.Result) {
			q["ounces"][0].Fields.Price = field(math.MaxInt64)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg, quotes, prices := fixture()
			cfg.GroupPriorities = []settingsdomain.GroupPriority{{GroupCode: "world"}}
			tt.change(&cfg, quotes, prices)
			got := calculation.Calculate("run", time.Now(), cfg, quotes, prices)
			if got.Status != domain.StatusUnavailable || got.Amounts.Price != nil || got.Error.Kind != "no_valid_quote" || got.Decisions[1].Error == nil || got.Decisions[1].Error.Kind != tt.kind {
				t.Fatalf("missing diagnostics: %+v", got)
			}
		})
	}
}

func TestCalculationRejectsStaleMappingsAndMixedCurrencies(t *testing.T) {
	cfg, quotes, prices := fixture()
	cfg.GroupPriorities = []settingsdomain.GroupPriority{{GroupCode: "local"}}
	cfg.Symbols[0].Extractors = nil
	got := calculation.Calculate("run", time.Now(), cfg, quotes, prices)
	if got.Status != domain.StatusUnavailable || got.Decisions[0].Reason != domain.ReasonConfigurationMismatch {
		t.Fatal("removed extractor remained eligible")
	}
	cfg, quotes, prices = fixture()
	quotes["grams"][0].ProviderCode = "old-provider"
	got = calculation.Calculate("run", time.Now(), cfg, quotes, prices)
	if got.GroupCode != "world" || got.Decisions[0].Reason != domain.ReasonConfigurationMismatch {
		t.Fatal("moved extractor remained eligible")
	}
	cfg, quotes, prices = fixture()
	cfg.Symbols[1].Conversion.ToCurrency = "usd"
	cfg.Symbols[1].Conversion.ExchangeRateCode = ""
	got = calculation.Calculate("run", time.Now(), cfg, quotes, prices)
	if got.Status != domain.StatusError || got.Error.Kind != "currency_conflict" || got.Amounts.Price != nil || len(got.Decisions) != 2 {
		t.Fatal("unlike target currencies were mixed or diagnostics lost")
	}
}
