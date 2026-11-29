package selection

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
)

func policy() domain.SelectionPolicy {
	return domain.SelectionPolicy{SymbolCode: "gold18", Currency: symboldomain.CurrencyRial,
		Aggregation:     settingsdomain.AggregationMean,
		GroupPriorities: []settingsdomain.GroupPriority{{GroupCode: "preferred", Priority: 1}, {GroupCode: "fallback", Priority: 2}}}
}

func field(value int64) *enginedomain.FieldResult {
	return &enginedomain.FieldResult{Value: &value, Status: enginedomain.FieldAvailable}
}

func quote(provider, extractor, group string, value, at int64) enginedomain.Quote {
	return enginedomain.Quote{ProviderCode: provider, ExtractorCode: extractor, FetcherCode: extractor + "-fetcher",
		GroupCode: group, SymbolCode: "gold18", Currency: symboldomain.CurrencyRial,
		ObservedAt: time.Unix(at, 0), Status: enginedomain.ExtractorSuccess,
		Fields: enginedomain.Fields{Price: field(value)}}
}

func TestProviderHasOneNewestValidVote(t *testing.T) {
	quotes := []enginedomain.Quote{
		quote("a", "old", "preferred", 10, 1),
		quote("a", "new", "preferred", 20, 2),
		quote("a", "failed", "preferred", 900, 3),
		quote("b", "other", "preferred", 40, 1),
		quote("c", "unused", "fallback", 900, 4),
	}
	quotes[2].Status = enginedomain.ExtractorFetchFailed
	got, err := Select(policy(), quotes)
	if err != nil || got.GroupCode != "preferred" || got.Amounts.Price == nil || *got.Amounts.Price != 30 ||
		!got.ObservedAt.Equal(time.Unix(2, 0)) {
		t.Fatalf("one-provider voting failed: %+v, %v", got, err)
	}
	for i, want := range []domain.SelectionReason{domain.ReasonSuperseded, domain.ReasonSelected,
		domain.ReasonUnavailable, domain.ReasonSelected, domain.ReasonGroupNotReached} {
		if got.Decisions[i].Reason != want {
			t.Fatalf("quote %d: reason %s, want %s", i, got.Decisions[i].Reason, want)
		}
	}
}

func TestFallbackAndStablePriorityOrdering(t *testing.T) {
	for _, status := range []enginedomain.ExtractorStatus{enginedomain.ExtractorMarketClosed, enginedomain.ExtractorError,
		enginedomain.ExtractorFetchFailed} {
		t.Run(string(status), func(t *testing.T) {
			first := quote("a", "first", "preferred", 900, 1)
			first.Status = status
			got, err := Select(policy(), []enginedomain.Quote{first, quote("b", "second", "fallback", 20, 2)})
			if err != nil || got.GroupCode != "fallback" || got.Amounts.Price == nil || *got.Amounts.Price != 20 {
				t.Fatalf("did not fall through %s: %+v, %v", status, got, err)
			}
		})
	}
	p := policy()
	p.GroupPriorities = []settingsdomain.GroupPriority{{GroupCode: "last", Priority: 9},
		{GroupCode: "fallback", Priority: 1}, {GroupCode: "preferred", Priority: 1}}
	before := slices.Clone(p.GroupPriorities)
	got, err := Select(p, []enginedomain.Quote{quote("a", "first", "preferred", 10, 1), quote("b", "second", "fallback", 20, 1)})
	if err != nil || got.GroupCode != "fallback" || !reflect.DeepEqual(before, p.GroupPriorities) {
		t.Fatalf("priority ties or input ordering changed: %+v, %v", got, err)
	}
}

func TestSelectionDoesNotMixSymbolsCurrenciesOrUnconfiguredGroups(t *testing.T) {
	quotes := []enginedomain.Quote{quote("a", "domestic", "preferred", 10, 1),
		quote("b", "global", "preferred", 1000, 2), quote("c", "settlement", "preferred", 2000, 3),
		quote("d", "unselected", "Preferred", 3000, 4)}
	quotes[1].Currency = symboldomain.CurrencyUSD
	quotes[2].SymbolCode = "gold18-next-day"
	got, err := Select(policy(), quotes)
	if err != nil || got.Amounts.Price == nil || *got.Amounts.Price != 10 {
		t.Fatalf("unrelated quotes affected selection: %+v, %v", got, err)
	}
	for i, want := range []domain.SelectionReason{domain.ReasonSelected, domain.ReasonCurrencyMismatch,
		domain.ReasonSymbolMismatch, domain.ReasonGroupNotSelected} {
		if got.Decisions[i].Reason != want {
			t.Fatalf("quote %d: %s, want %s", i, got.Decisions[i].Reason, want)
		}
	}
	p := policy()
	p.GroupPriorities = nil
	got, err = Select(p, quotes)
	if err != nil || got.GroupCode != "" || got.Amounts.Price != nil || !got.ObservedAt.IsZero() {
		t.Fatalf("empty configuration implicitly selected groups: %+v, %v", got, err)
	}
	p.SymbolCode, p.Currency = "gold18", symboldomain.CurrencyUSD
	p.GroupPriorities = policy().GroupPriorities
	got, err = Select(p, quotes)
	if err != nil || got.Amounts.Price == nil || *got.Amounts.Price != 1000 || got.Currency != symboldomain.CurrencyUSD {
		t.Fatalf("USD quote was converted or rounded as rial: %+v, %v", got, err)
	}
}

func TestPartialFieldsKeepDiagnosticsAndDoNotMergeOlderValues(t *testing.T) {
	quotes := []enginedomain.Quote{quote("a", "old", "preferred", 100, 1),
		quote("a", "new", "preferred", 20, 2), quote("b", "other", "preferred", 40, 3)}
	quotes[0].Fields.SellPrice = field(999)
	quotes[1].Status = enginedomain.ExtractorPartial
	quotes[1].Fields.Price.Raw = json.RawMessage(`"20.99"`)
	quotes[1].Fields.BuyPrice = field(0)
	quotes[1].Fields.SellPrice = &enginedomain.FieldResult{Status: enginedomain.FieldError, Value: new(int64(900)),
		Error: &enginedomain.Failure{Message: "missing sell path", Path: "$.sell"}}
	quotes[1].Fields.Fee = field(0)
	quotes[2].Fields.SellPrice = field(50)
	quotes[2].Fields.Fee = field(4)
	before, _ := json.Marshal(quotes)
	got, err := Select(policy(), quotes)
	if err != nil || got.Amounts.Price == nil || *got.Amounts.Price != 30 || got.Amounts.BuyPrice == nil ||
		*got.Amounts.BuyPrice != 0 || got.Amounts.SellPrice == nil || *got.Amounts.SellPrice != 50 ||
		got.Amounts.Fee == nil || *got.Amounts.Fee != 2 {
		t.Fatalf("partial fields or zero were lost, or older values merged: %+v, %v", got, err)
	}
	after, _ := json.Marshal(quotes)
	if string(before) != string(after) {
		t.Fatal("source observations changed")
	}
	for i := range quotes {
		if !reflect.DeepEqual(got.Decisions[i].Quote, quotes[i]) {
			t.Fatal("a rejected quote, raw value or diagnostic was discarded")
		}
	}
	*got.Amounts.Price = 500
	if *quotes[1].Fields.Price.Value != 20 {
		t.Fatal("aggregated value aliases a source amount")
	}
}

func TestFieldAvailabilityAndNoInventedMidpoint(t *testing.T) {
	for _, test := range []struct {
		name   string
		fields enginedomain.Fields
		want   domain.SelectionReason
	}{
		{"fee alone", enginedomain.Fields{Fee: field(5)}, domain.ReasonUnavailable},
		{"closed price", enginedomain.Fields{Price: &enginedomain.FieldResult{Status: enginedomain.FieldMarketClosed}, Fee: field(5)}, domain.ReasonMarketClosed},
		{"omitted price", enginedomain.Fields{Price: &enginedomain.FieldResult{Status: enginedomain.FieldOmitted}}, domain.ReasonUnavailable},
		{"unusable available", enginedomain.Fields{Price: &enginedomain.FieldResult{Status: enginedomain.FieldAvailable}}, domain.ReasonUnavailable},
		{"buy and sell", enginedomain.Fields{BuyPrice: field(10), SellPrice: field(20)}, domain.ReasonSelected},
	} {
		t.Run(test.name, func(t *testing.T) {
			q := quote("a", "quote", "preferred", 0, 1)
			q.Fields = test.fields
			got, err := Select(policy(), []enginedomain.Quote{q})
			if err != nil || got.Decisions[0].Reason != test.want || got.Amounts.Price != nil {
				t.Fatalf("field presence changed: %+v, %v", got, err)
			}
			if test.want == domain.ReasonSelected && (got.Amounts.BuyPrice == nil || *got.Amounts.BuyPrice != 10 ||
				got.Amounts.SellPrice == nil || *got.Amounts.SellPrice != 20) {
				t.Fatal("buy/sell-only quote lost its amounts")
			}
		})
	}
}

func TestUnavailableQuoteDoesNotVote(t *testing.T) {
	for _, withFailure := range []bool{true, false} {
		q := quote("a", "bad", "preferred", 900, 1)
		if withFailure {
			q.Error = &enginedomain.Failure{Message: "invalid document"}
		} else {
			q.Metadata.QuoteIssue = new("provider is updating")
		}
		got, err := Select(policy(), []enginedomain.Quote{q, quote("b", "fallback", "fallback", 10, 2)})
		if err != nil || got.GroupCode != "fallback" || got.Decisions[0].Reason != domain.ReasonUnavailable {
			t.Fatalf("unavailable source voted: %+v, %v", got, err)
		}
	}
}

func TestEqualTimeProviderSelectionIgnoresHashOrdering(t *testing.T) {
	quotes := []enginedomain.Quote{quote("a", "z", "preferred", 100, 1),
		quote("a", "a", "preferred", 20, 1), quote("b", "b", "preferred", 40, 1)}
	for range len(quotes) {
		got, err := Select(policy(), quotes)
		if err != nil || got.Amounts.Price == nil || *got.Amounts.Price != 30 {
			t.Fatalf("hash ordering changed price: %+v, %v", got, err)
		}
		quotes = append(quotes[1:], quotes[0])
	}
}

func TestNoPriceAndUnsupportedAggregation(t *testing.T) {
	got, err := Select(policy(), nil)
	if err != nil || got.GroupCode != "" || got.Amounts.Price != nil || len(got.Decisions) != 0 {
		t.Fatalf("empty cache invented a price: %+v, %v", got, err)
	}
	p := policy()
	p.Aggregation = "unknown"
	if _, err := Select(p, nil); err == nil {
		t.Fatal("unknown aggregation silently fell back to another rule")
	}
}
