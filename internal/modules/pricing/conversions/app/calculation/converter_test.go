package calculation

import (
	"errors"
	"math"
	"reflect"
	"strconv"
	"sync"
	"testing"
	"time"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/selection"
	calculatordomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	"github.com/PapilioVPN/price-api/internal/shared/money"
)

func policy() domain.Conversion {
	return domain.Conversion{SymbolCode: "gold-quote", AssetCode: "gold", FromCurrency: symboldomain.CurrencyRial,
		ToCurrency: symboldomain.CurrencyRial, Multiplier: "1", Divisor: "1", RoundingIncrement: 1}
}

func source(currency symboldomain.Currency, price int64) domain.ConversionInput {
	return domain.ConversionInput{SymbolCode: "gold-quote", Currency: currency, Amounts: money.Amounts{Price: &price}}
}

func TestConvertUnitsAndCurrencies(t *testing.T) {
	for _, test := range []struct {
		name                 string
		from, to             symboldomain.Currency
		multiplier, divisor  string
		price, quantum, want int64
		rate                 *domain.ExchangeRate
	}{
		{"identity", "rial", "rial", "1", "1", 9007199254740993, 1, 9007199254740993, nil},
		{"mazane to gram", "rial", "rial", "1", "4.331802", 43318020, 100, 10000000, nil},
		{"gram to mazane", "rial", "rial", "4.331802", "1", 10000000, 1000, 43318000, nil},
		{"purity ratio", "rial", "rial", "995", "750", 7500000, 100, 9950000, nil},
		{"round only at end", "rial", "rial", "3", "2", 5, 1, 8, nil},
		{"ounce cents to gram rial", "usd", "rial", "0.750", "31.1034768", 230000, 100, 55460000,
			&domain.ExchangeRate{AssetCode: "dollar", Price: 1000000, ObservedAt: time.Unix(8, 0)}},
		{"gram rial to ounce cents", "rial", "usd", "31.1034768", "0.750", 55460000, 1, 230000,
			&domain.ExchangeRate{AssetCode: "dollar", Price: 1000000}},
		{"same currency needs no rate", "usd", "usd", "0.750", "31.1034768", 230000, 1, 5546, nil},
		{"keep fractional rial until round", "usd", "rial", "1", "1", 1, 1, 2,
			&domain.ExchangeRate{AssetCode: "dollar", Price: 150}},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := policy()
			p.FromCurrency, p.ToCurrency = test.from, test.to
			p.Multiplier, p.Divisor, p.RoundingIncrement = test.multiplier, test.divisor, test.quantum
			if test.from != test.to {
				p.ExchangeRateCode = "dollar"
			}
			converter, err := Prepare(p)
			if err != nil {
				t.Fatal(err)
			}
			input := source(test.from, test.price)
			got, err := converter.Convert(input, test.rate)
			if err != nil || got.Amounts.Price == nil || *got.Amounts.Price != test.want {
				t.Fatalf("conversion = %+v, %v; want %d", got, err, test.want)
			}
			if got.AssetCode != "gold" || got.Currency != test.to || !reflect.DeepEqual(got.Input, input) ||
				got.Trace.Multiplier != test.multiplier || got.Trace.Divisor != test.divisor || got.Trace.RoundingIncrement != test.quantum ||
				!reflect.DeepEqual(got.Trace.ExchangeRate, test.rate) {
				t.Fatal("conversion lost its identity, original amounts or calculation inputs")
			}
			if got.Amounts.BuyPrice != nil || got.Amounts.SellPrice != nil || got.Amounts.Fee != nil {
				t.Fatal("absent fields became calculated values")
			}
		})
	}
}

func TestFieldsRemainIndependentAndInputsRemainUnchanged(t *testing.T) {
	p := policy()
	p.Multiplier, p.Divisor, p.RoundingIncrement = "3", "2", 100
	converter, err := Prepare(p)
	if err != nil {
		t.Fatal(err)
	}
	input := source("rial", 100)
	input.Amounts.BuyPrice, input.Amounts.SellPrice, input.Amounts.Fee = new(int64(0)), new(int64(300)), new(int64(-100))
	got, err := converter.Convert(input, nil)
	if err != nil || got.Amounts.Price == nil || *got.Amounts.Price != 200 || got.Amounts.BuyPrice == nil ||
		*got.Amounts.BuyPrice != 0 || got.Amounts.SellPrice == nil || *got.Amounts.SellPrice != 400 ||
		got.Amounts.Fee == nil || *got.Amounts.Fee != -200 {
		t.Fatalf("field presence or nearest-even settlement changed: %+v, %v", got, err)
	}
	if *input.Amounts.Price != 100 || *input.Amounts.SellPrice != 300 || *input.Amounts.Fee != -100 {
		t.Fatal("conversion mutated original amounts")
	}
	*got.Amounts.Price = 0
	if *input.Amounts.Price != 100 {
		t.Fatal("output aliases the original price")
	}
	input.Amounts.Price = nil
	got, err = converter.Convert(input, nil)
	if err != nil || got.Amounts.Price != nil || got.Amounts.BuyPrice == nil || got.Amounts.SellPrice == nil {
		t.Fatal("buy/sell-only input acquired a midpoint or lost its values")
	}
}

func TestPrepareRejectsInvalidConversion(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*domain.Conversion)
	}{
		{"symbol", func(p *domain.Conversion) { p.SymbolCode = "" }},
		{"asset", func(p *domain.Conversion) { p.AssetCode = " " }},
		{"source currency", func(p *domain.Conversion) { p.FromCurrency = "other" }},
		{"target currency", func(p *domain.Conversion) { p.ToCurrency = "other" }},
		{"invalid multiplier", func(p *domain.Conversion) { p.Multiplier = "bad" }},
		{"zero multiplier", func(p *domain.Conversion) { p.Multiplier = "0" }},
		{"negative multiplier", func(p *domain.Conversion) { p.Multiplier = "-1" }},
		{"invalid divisor", func(p *domain.Conversion) { p.Divisor = "bad" }},
		{"zero divisor", func(p *domain.Conversion) { p.Divisor = "0" }},
		{"negative divisor", func(p *domain.Conversion) { p.Divisor = "-1" }},
		{"zero quantum", func(p *domain.Conversion) { p.RoundingIncrement = 0 }},
		{"negative quantum", func(p *domain.Conversion) { p.RoundingIncrement = -1 }},
		{"missing rate code", func(p *domain.Conversion) { p.FromCurrency = "usd" }},
		{"unused rate code", func(p *domain.Conversion) { p.ExchangeRateCode = "dollar" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := policy()
			test.change(&p)
			if _, err := Prepare(p); !errors.Is(err, domain.ErrInvalidConversion) {
				t.Fatalf("invalid conversion accepted: %v", err)
			}
		})
	}
}

func TestConvertRejectsUnavailableAndMismatchedInputs(t *testing.T) {
	p := policy()
	p.FromCurrency, p.ExchangeRateCode = "usd", "dollar"
	converter, err := Prepare(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, rate := range []*domain.ExchangeRate{nil, {AssetCode: "dollar", Price: 0}, {AssetCode: "dollar", Price: -1}} {
		if _, err := converter.Convert(source("usd", 100), rate); !errors.Is(err, domain.ErrConversionUnavailable) {
			t.Fatalf("unavailable rate became a price: %v", err)
		}
	}
	rate := &domain.ExchangeRate{AssetCode: "dollar", Price: 1000000}
	for _, test := range []struct {
		change func(*domain.ConversionInput)
		want   error
	}{
		{func(s *domain.ConversionInput) { s.SymbolCode = "another-unit" }, domain.ErrInvalidConversion},
		{func(s *domain.ConversionInput) { s.Currency = "rial" }, domain.ErrInvalidConversion},
	} {
		input := source("usd", 100)
		test.change(&input)
		if _, err := converter.Convert(input, rate); !errors.Is(err, test.want) {
			t.Fatalf("mismatched input accepted: %v", err)
		}
	}
	rate.AssetCode = "Dollar"
	if _, err := converter.Convert(source("usd", 100), rate); !errors.Is(err, domain.ErrInvalidConversion) {
		t.Fatalf("wrong rate code accepted: %v", err)
	}
}

func TestConversionKeepsInt64BoundsAndRejectsOverflowWithoutPartialResults(t *testing.T) {
	for _, value := range []int64{math.MinInt64, math.MaxInt64} {
		converter, err := Prepare(policy())
		if err != nil {
			t.Fatal(err)
		}
		got, err := converter.Convert(source("rial", value), nil)
		if err != nil || got.Amounts.Price == nil || *got.Amounts.Price != value {
			t.Fatalf("valid int64 changed: %+v, %v", got, err)
		}
	}
	for _, test := range []struct {
		multiplier, divisor string
		quantum             int64
	}{
		{"2", "1", 1}, {"1", "1", 1000},
	} {
		p := policy()
		p.Multiplier, p.Divisor, p.RoundingIncrement = test.multiplier, test.divisor, test.quantum
		converter, err := Prepare(p)
		if err != nil {
			t.Fatal(err)
		}
		input := source("rial", 1)
		input.Amounts.SellPrice = new(int64(math.MaxInt64))
		got, err := converter.Convert(input, nil)
		if !errors.Is(err, domain.ErrAmountOverflow) || !reflect.DeepEqual(got, domain.ConvertedAmounts{}) || *input.Amounts.SellPrice != math.MaxInt64 {
			t.Fatalf("overflow wrapped or returned partial prices: %+v, %v", got, err)
		}
	}
}

func TestPreparedConversionUsesFreshRatesAndSupportsConcurrentCalls(t *testing.T) {
	p := policy()
	p.FromCurrency, p.ExchangeRateCode = "usd", "dollar"
	converter, err := Prepare(p)
	if err != nil {
		t.Fatal(err)
	}
	input := source("usd", 100)
	var wg sync.WaitGroup
	for i := int64(1); i <= 20; i++ {
		wg.Go(func() {
			rate := &domain.ExchangeRate{AssetCode: "dollar", Price: i * 10000, ObservedAt: time.Unix(i, 0)}
			got, err := converter.Convert(input, rate)
			if err != nil || got.Amounts.Price == nil || *got.Amounts.Price != rate.Price ||
				got.Trace.ExchangeRate == nil || !reflect.DeepEqual(*got.Trace.ExchangeRate, *rate) {
				t.Errorf("prepared conversion retained another call's rate: %+v, %v", got, err)
				return
			}
			rate.Price = 0
			if got.Trace.ExchangeRate.Price != i*10000 {
				t.Error("trace aliases a mutable rate input")
			}
		})
	}
	wg.Wait()
}

func TestConvertingSourcesBeforeAggregationKeepsTheCorrectRialMean(t *testing.T) {
	p := policy()
	p.FromCurrency, p.ExchangeRateCode = "usd", "dollar"
	converter, err := Prepare(p)
	if err != nil {
		t.Fatal(err)
	}
	var quotes []enginedomain.Quote
	for i, cents := range []int64{101, 102} {
		converted, err := converter.Convert(source("usd", cents), &domain.ExchangeRate{AssetCode: "dollar", Price: 100000})
		if err != nil {
			t.Fatal(err)
		}
		quotes = append(quotes, enginedomain.Quote{SymbolCode: p.SymbolCode, Currency: converted.Currency,
			ProviderCode: strconv.Itoa(i), GroupCode: "domestic", Status: enginedomain.ExtractorSuccess,
			Fields: enginedomain.Fields{Price: &enginedomain.FieldResult{Value: converted.Amounts.Price, Status: enginedomain.FieldAvailable}}})
	}
	got, err := selection.Select(calculatordomain.SelectionPolicy{SymbolCode: p.SymbolCode, Currency: p.ToCurrency,
		Aggregation: settingsdomain.AggregationMean, GroupPriorities: []settingsdomain.GroupPriority{{GroupCode: "domestic"}}}, quotes)
	// Averaging cents first would round 101.5 to 102 and incorrectly produce
	// 102000 rials. Converting each source first preserves the 101500-rial mean.
	if err != nil || got.Amounts.Price == nil || *got.Amounts.Price != 101500 {
		t.Fatalf("source-currency rounding changed the result: %+v, %v", got, err)
	}
}
