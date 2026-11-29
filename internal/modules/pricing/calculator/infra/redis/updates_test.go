package redis

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	"github.com/PapilioVPN/price-api/internal/shared/money"
)

func TestPreparedFramesPreserveVisibilityExactNumbersAndEncoderFailure(t *testing.T) {
	price := int64(9007199254740993)
	value := domain.PriceUpdate{Public: true, Result: domain.Result{AssetCode: "GOLD", Amounts: money.Amounts{Price: &price}}}
	calls := 0
	u := Updates{EncodePrivate: func(result domain.Result) ([]byte, error) { calls++; return json.Marshal(result) }}
	got, err := u.prepare(value)
	if err != nil || string(got.public) != `{"code":"GOLD","price":9007199254740993}` || calls != 1 {
		t.Fatal(got, err, calls)
	}
	var original domain.Result
	if err := json.Unmarshal(got.private, &original); err != nil || original.AssetCode != value.Result.AssetCode || *original.Amounts.Price != price {
		t.Fatal("private frame changed", err)
	}
	value.Public = false
	hidden, err := u.prepare(value)
	if err != nil || hidden.public != nil || !bytes.Equal(hidden.private, got.private) {
		t.Fatal("hidden asset leaked or private price changed", err)
	}
	value.Public = true
	value.Result.Amounts.Price = nil
	if got, err := u.prepare(value); err != nil || got.public != nil || got.private == nil {
		t.Fatal("missing reference price substituted", err)
	}
	want := errors.New("encode failed")
	u.EncodePrivate = func(domain.Result) ([]byte, error) { return nil, want }
	if _, err := u.prepare(value); !errors.Is(err, want) {
		t.Fatal("encoder failure lost", err)
	}
}
