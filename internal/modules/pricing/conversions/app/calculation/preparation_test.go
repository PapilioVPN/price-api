package calculation

import (
	"sync"
	"testing"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
)

func conversionPolicy() domain.Conversion {
	return domain.Conversion{SymbolCode: "ounce", AssetCode: "gold18", FromCurrency: "usd", ToCurrency: "rial", Multiplier: "0.750", Divisor: "31.1034768", ExchangeRateCode: "usd", RoundingIncrement: 1}
}

func TestPreparationReusesOnlyExactPoliciesAndNeverRetainsRates(t *testing.T) {
	var cache Preparer
	policy := conversionPolicy()
	first, err := cache.Prepare(policy)
	if err != nil {
		t.Fatal(err)
	}
	second, err := cache.Prepare(policy)
	if err != nil || first != second {
		t.Fatal("unchanged conversion recompiled", err)
	}
	// Even an edit without a timestamp change must replace the plan.
	policy.Multiplier = "0.995"
	changed, err := cache.Prepare(policy)
	if err != nil || changed == first {
		t.Fatal("changed policy reused", err)
	}
	policy.Divisor = "0"
	if _, err := cache.Prepare(policy); err == nil {
		t.Fatal("invalid replacement accepted")
	}
	var group sync.WaitGroup
	for range 10 {
		group.Go(func() {
			if _, err := cache.Prepare(conversionPolicy()); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
}

func BenchmarkConversionPreparation(b *testing.B) {
	policy := conversionPolicy()
	b.Run("parse", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := Prepare(policy); err != nil {
				b.Fatal(err)
			}
		}
	})
	var cache Preparer
	if _, err := cache.Prepare(policy); err != nil {
		b.Fatal(err)
	}
	b.Run("prepared", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := cache.Prepare(policy); err != nil {
				b.Fatal(err)
			}
		}
	})
}
