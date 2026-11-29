package redis

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	"github.com/PapilioVPN/price-api/internal/shared/money"
)

func TestSnapshotMatchesFullDecodeWithoutHydratingDiagnosticFields(t *testing.T) {
	price, buy, fee := int64(9007199254740993), int64(0), int64(-4000)
	want := domain.PriceSnapshot{AssetCode: "GOLD", Currency: "rial", Amounts: money.Amounts{Price: &price, BuyPrice: &buy, Fee: &fee}}
	encoded, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	// An opaque diagnostic value is valid JSON, but cannot decode as []QuoteDecision.
	// A small read must not inspect it; the full read still catches its bad schema.
	encoded = append(encoded[:len(encoded)-1], []byte(`,"Decisions":{"opaque":"diagnostic"}}`)...)
	got, err := decodeSnapshot("GOLD", encoded)
	if err != nil || !reflect.DeepEqual(got, &want) {
		t.Fatal(got, err)
	}
	if _, err := decode("GOLD", string(encoded)); err == nil {
		t.Fatal("full diagnostics were not independently decoded")
	}
	if _, err := decodeSnapshot("OTHER", encoded); err == nil {
		t.Fatal("identity mismatch ignored")
	}
	if _, err := decodeSnapshot("GOLD", []byte(`{"AssetCode":"GOLD",`)); err == nil {
		t.Fatal("invalid JSON ignored")
	}
}

func BenchmarkPriceReadProjection(b *testing.B) {
	price := int64(9007199254740993)
	value := domain.Result{AssetCode: "GOLD", Amounts: money.Amounts{Price: &price}, Decisions: make([]domain.QuoteDecision, 30)}
	for i := range value.Decisions {
		value.Decisions[i].Quote.ProviderCode = strings.Repeat("provider", 4)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("full", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := decode("GOLD", string(encoded)); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("snapshot", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := decodeSnapshot("GOLD", encoded); err != nil {
				b.Fatal(err)
			}
		}
	})
}
