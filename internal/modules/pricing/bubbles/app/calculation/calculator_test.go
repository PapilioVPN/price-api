package calculation_test

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/calculation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	calculatordomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	conversiondomain "github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	"github.com/PapilioVPN/price-api/internal/shared/money"
)

func amount(value int64) *int64 { return &value }

func field(value int64) *enginedomain.FieldResult {
	return &enginedomain.FieldResult{Status: enginedomain.FieldAvailable, Value: amount(value), Raw: json.RawMessage(`"original"`)}
}

func fixture() (domain.Settings, calculatordomain.Configuration, map[string][]enginedomain.Quote, map[string]calculatordomain.Result) {
	settings := domain.Settings{BubbleCode: "gold", SymbolCodes: []string{"ounce"}, Aggregation: settingsdomain.AggregationMean,
		GroupPriorities: []settingsdomain.GroupPriority{{GroupCode: "world"}}}
	cfg := calculatordomain.Configuration{AssetID: 1, AssetCode: "gold", Aggregation: settingsdomain.AggregationMax,
		GroupPriorities: []settingsdomain.GroupPriority{{GroupCode: "domestic"}}}
	for _, code := range []string{"ounce", "local"} {
		currency, group, rate, multiplier, divisor := "usd", "world", "dollar", "0.75", "2"
		if code == "local" {
			currency, group, rate, multiplier, divisor = "rial", "domestic", "", "1", "1"
		}
		cfg.Symbols = append(cfg.Symbols, calculatordomain.SymbolConfiguration{Code: code, Currency: symboldomain.Currency(currency),
			Conversion: &conversiondomain.Conversion{SymbolCode: code, AssetCode: "gold", FromCurrency: symboldomain.Currency(currency),
				ToCurrency: "rial", Multiplier: multiplier, Divisor: divisor, ExchangeRateCode: rate, RoundingIncrement: 1},
			Extractors: []calculatordomain.ExtractorIdentity{{ExtractorCode: code, FetcherCode: "request", ProviderCode: "supplier", GroupCode: group}}})
	}
	quotes := map[string][]enginedomain.Quote{}
	for _, symbol := range cfg.Symbols {
		identity := symbol.Extractors[0]
		quotes[symbol.Code] = []enginedomain.Quote{{RunID: "fetch", SymbolCode: symbol.Code, Currency: symbol.Currency,
			ExtractorCode: identity.ExtractorCode, FetcherCode: identity.FetcherCode, ProviderCode: identity.ProviderCode,
			GroupCode: identity.GroupCode, Status: enginedomain.ExtractorSuccess, ObservedAt: time.Unix(1, 0).UTC(),
			Fields: enginedomain.Fields{Price: field(10000), BuyPrice: field(9900), SellPrice: field(10100), Fee: field(5)}}}
	}
	prices := map[string]calculatordomain.Result{
		"gold": {RunID: "asset", AssetID: 1, AssetCode: "gold", Status: calculatordomain.StatusSuccess, Currency: "rial",
			Amounts:    money.Amounts{Price: amount(4000000), BuyPrice: amount(3990000), SellPrice: amount(4010000), Fee: amount(20)},
			ObservedAt: time.Unix(2, 0).UTC()},
		"dollar": {AssetCode: "dollar", Status: calculatordomain.StatusSuccess, Currency: "rial",
			Amounts: money.Amounts{Price: amount(100000)}, ObservedAt: time.Unix(3, 0).UTC()},
	}
	return settings, cfg, quotes, prices
}

func TestBubbleUsesCachedPriceAndKeepsReferenceSteps(t *testing.T) {
	settings, cfg, quotes, prices := fixture()
	before, err := json.Marshal([]any{settings, cfg, quotes, prices})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Unix(4, 0).UTC()
	got := calculation.Calculate("bubble", at, settings, cfg, quotes, prices)
	// 10000 cents × 0.75 ÷ 2 × 100000 rials/dollar ÷ 100 = 3750000.
	// The cached domestic price stays 4000000, giving a 250000-rial bubble.
	if got.Status != domain.StatusSuccess || got.Price == nil || *got.Price != 250000 || got.Currency != "rial" ||
		got.Error != nil || got.RunID != "bubble" || !got.CalculatedAt.Equal(at) {
		t.Fatalf("bubble: %+v", got)
	}
	if !reflect.DeepEqual(*got.Asset, prices["gold"]) || !reflect.DeepEqual(got.Settings, settings) {
		t.Fatal("cached asset amounts/trace or reference settings changed")
	}
	reference := got.Reference
	if reference.Status != calculatordomain.StatusSuccess || reference.GroupCode != "world" ||
		*reference.Amounts.Price != 3750000 || *reference.Amounts.BuyPrice != 3712500 ||
		*reference.Amounts.SellPrice != 3787500 || *reference.Amounts.Fee != 1875 || len(reference.Decisions) != 1 {
		t.Fatalf("reference: %+v", reference)
	}
	decision := reference.Decisions[0]
	if decision.Reason != calculatordomain.ReasonSelected || !reflect.DeepEqual(decision.Quote, quotes["ounce"][0]) ||
		decision.Conversion.Trace.ExchangeRate.Price != 100000 || decision.Conversion.Trace.Multiplier != "0.75" ||
		decision.Conversion.Trace.Divisor != "2" || !reflect.DeepEqual(decision.ConversionPolicy, cfg.Symbols[0].Conversion) {
		t.Fatal("source input, conversion policy, exchange rate or selection trace was lost")
	}
	after, err := json.Marshal([]any{settings, cfg, quotes, prices})
	if err != nil || string(before) != string(after) {
		t.Fatal("calculation mutated input snapshots")
	}
	rate := prices["dollar"]
	rate.Amounts.Price = amount(200000)
	prices["dollar"] = rate
	next := calculation.Calculate("next", at, settings, cfg, quotes, prices)
	if next.Status != domain.StatusSuccess || *next.Price != -3500000 || *got.Price != 250000 {
		t.Fatal("fresh cached exchange rate was not used")
	}
}

func TestBubbleUsesItsOwnGroupOrderAndOneVotePerProvider(t *testing.T) {
	settings, cfg, quotes, prices := fixture()
	settings.GroupPriorities = []settingsdomain.GroupPriority{{GroupCode: "closed", Priority: 0}, {GroupCode: "world", Priority: 1}}
	base := quotes["ounce"][0]
	for _, entry := range []struct {
		code, provider, group string
		price                 int64
		at                    int64
		status                enginedomain.ExtractorStatus
	}{
		{"closed", "closed", "closed", 99999, 10, enginedomain.ExtractorMarketClosed},
		{"newer", "supplier", "world", 12000, 2, enginedomain.ExtractorSuccess},
		{"other", "other", "world", 14000, 1, enginedomain.ExtractorSuccess},
	} {
		quote := base
		quote.ExtractorCode, quote.ProviderCode, quote.GroupCode = entry.code, entry.provider, entry.group
		quote.Status, quote.ObservedAt, quote.Fields.Price = entry.status, time.Unix(entry.at, 0).UTC(), field(entry.price)
		quotes["ounce"] = append(quotes["ounce"], quote)
		cfg.Symbols[0].Extractors = append(cfg.Symbols[0].Extractors, calculatordomain.ExtractorIdentity{
			ExtractorCode: entry.code, FetcherCode: quote.FetcherCode, ProviderCode: entry.provider, GroupCode: entry.group})
	}
	got := calculation.Calculate("run", time.Now(), settings, cfg, quotes, prices)
	if got.Status != domain.StatusSuccess || *got.Reference.Amounts.Price != 4875000 || *got.Price != -875000 ||
		got.Reference.GroupCode != "world" || got.Reference.Decisions[0].Reason != calculatordomain.ReasonSuperseded ||
		got.Reference.Decisions[1].Reason != calculatordomain.ReasonMarketClosed {
		t.Fatalf("reference did not use its own mean/group/provider policy: %+v", got)
	}
}

func TestBubbleUnavailableInputsDoNotInventAPrice(t *testing.T) {
	tests := []struct {
		name, kind string
		change     func(*domain.Settings, *calculatordomain.Configuration, map[string][]enginedomain.Quote, map[string]calculatordomain.Result)
	}{
		{"missing asset", "asset_price_unavailable", func(_ *domain.Settings, _ *calculatordomain.Configuration, _ map[string][]enginedomain.Quote, p map[string]calculatordomain.Result) {
			delete(p, "gold")
		}},
		{"failed asset attempt", "asset_price_unavailable", func(_ *domain.Settings, _ *calculatordomain.Configuration, _ map[string][]enginedomain.Quote, p map[string]calculatordomain.Result) {
			asset := p["gold"]
			asset.Status = calculatordomain.StatusUnavailable
			p["gold"] = asset
		}},
		{"asset has only buy and sell", "asset_price_unavailable", func(_ *domain.Settings, _ *calculatordomain.Configuration, _ map[string][]enginedomain.Quote, p map[string]calculatordomain.Result) {
			asset := p["gold"]
			asset.Amounts.Price = nil
			p["gold"] = asset
		}},
		{"wrong cached asset identity", "asset_price_unavailable", func(_ *domain.Settings, _ *calculatordomain.Configuration, _ map[string][]enginedomain.Quote, p map[string]calculatordomain.Result) {
			asset := p["gold"]
			asset.AssetCode = "Gold"
			p["gold"] = asset
		}},
		{"missing rate", "reference_price_unavailable", func(_ *domain.Settings, _ *calculatordomain.Configuration, _ map[string][]enginedomain.Quote, p map[string]calculatordomain.Result) {
			delete(p, "dollar")
		}},
		{"missing quotes", "reference_price_unavailable", func(_ *domain.Settings, _ *calculatordomain.Configuration, q map[string][]enginedomain.Quote, _ map[string]calculatordomain.Result) {
			delete(q, "ounce")
		}},
		{"reference has only buy and sell", "reference_price_unavailable", func(_ *domain.Settings, _ *calculatordomain.Configuration, q map[string][]enginedomain.Quote, _ map[string]calculatordomain.Result) {
			q["ounce"][0].Fields.Price = nil
		}},
		{"no selected symbols", "reference_price_unavailable", func(s *domain.Settings, _ *calculatordomain.Configuration, _ map[string][]enginedomain.Quote, _ map[string]calculatordomain.Result) {
			s.SymbolCodes = nil
		}},
		{"no selected groups", "reference_price_unavailable", func(s *domain.Settings, _ *calculatordomain.Configuration, _ map[string][]enginedomain.Quote, _ map[string]calculatordomain.Result) {
			s.GroupPriorities = nil
		}},
		{"selected symbol is no longer eligible", "reference_price_unavailable", func(_ *domain.Settings, c *calculatordomain.Configuration, _ map[string][]enginedomain.Quote, _ map[string]calculatordomain.Result) {
			c.Symbols = c.Symbols[1:]
		}},
		{"no implicit domestic fallback", "reference_price_unavailable", func(s *domain.Settings, _ *calculatordomain.Configuration, _ map[string][]enginedomain.Quote, _ map[string]calculatordomain.Result) {
			s.GroupPriorities = []settingsdomain.GroupPriority{{GroupCode: "domestic"}}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			settings, cfg, quotes, prices := fixture()
			tt.change(&settings, &cfg, quotes, prices)
			got := calculation.Calculate("run", time.Now(), settings, cfg, quotes, prices)
			if got.Status != domain.StatusUnavailable || got.Price != nil || got.Error == nil || got.Error.Kind != tt.kind || got.Reference == nil {
				t.Fatalf("unavailable result: %+v", got)
			}
			if asset, found := prices["gold"]; found && !reflect.DeepEqual(*got.Asset, asset) {
				t.Fatal("unavailable calculation lost the asset input")
			}
			if tt.name == "missing rate" && got.Reference.Decisions[0].Error.Kind != "exchange_rate_unavailable" {
				t.Fatal("missing conversion diagnostic")
			}
		})
	}
}

func TestBubbleRejectsMismatchedConfigurationAndCurrency(t *testing.T) {
	settings, cfg, quotes, prices := fixture()
	cfg.AssetCode = "Gold"
	got := calculation.Calculate("run", time.Now(), settings, cfg, quotes, prices)
	if got.Status != domain.StatusError || got.Price != nil || got.Error.Kind != "invalid_configuration" || got.Reference != nil {
		t.Fatalf("wrong configuration: %+v", got)
	}
	settings, cfg, quotes, prices = fixture()
	asset := prices["gold"]
	asset.Currency = "usd"
	prices["gold"] = asset
	got = calculation.Calculate("run", time.Now(), settings, cfg, quotes, prices)
	if got.Status != domain.StatusError || got.Price != nil || got.Error.Kind != "currency_mismatch" || got.Reference == nil || got.Asset == nil {
		t.Fatalf("mixed currencies: %+v", got)
	}
	settings, cfg, quotes, prices = fixture()
	settings.Aggregation = "invalid"
	got = calculation.Calculate("run", time.Now(), settings, cfg, quotes, prices)
	if got.Status != domain.StatusError || got.Price != nil || got.Error.Kind != "reference_error" || got.Reference.Error.Kind != "invalid_configuration" {
		t.Fatalf("lost reference error: %+v", got)
	}
}

func TestBubbleSignedDifferenceAndInt64Bounds(t *testing.T) {
	for _, tt := range []struct {
		name             string
		asset, reference int64
		want             int64
		overflow         bool
	}{
		{"positive", 10, 3, 7, false},
		{"negative", 3, 10, -7, false},
		{"equal", 10, 10, 0, false},
		{"present zero asset", 0, 10, -10, false},
		{"present zero reference", 10, 0, 10, false},
		{"maximum", math.MaxInt64, 0, math.MaxInt64, false},
		{"minimum", math.MinInt64, 0, math.MinInt64, false},
		{"positive overflow", math.MaxInt64, -1, 0, true},
		{"negative overflow", math.MinInt64, 1, 0, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			settings, cfg, quotes, prices := fixture()
			settings.SymbolCodes = []string{"local"}
			settings.GroupPriorities = []settingsdomain.GroupPriority{{GroupCode: "domestic"}}
			quotes["local"][0].Fields.Price = field(tt.reference)
			asset := prices["gold"]
			asset.Amounts.Price = amount(tt.asset)
			prices["gold"] = asset
			got := calculation.Calculate("run", time.Now(), settings, cfg, quotes, prices)
			if tt.overflow {
				if got.Status != domain.StatusError || got.Price != nil || got.Error.Kind != "amount_overflow" ||
					got.Reference == nil || got.Asset == nil {
					t.Fatalf("overflow: %+v", got)
				}
			} else if got.Status != domain.StatusSuccess || got.Price == nil || *got.Price != tt.want {
				t.Fatalf("signed difference: %+v", got)
			}
		})
	}
}
