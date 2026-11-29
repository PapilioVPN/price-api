package money

import (
	"errors"
	"math"
	"math/big"
	"reflect"
	"strings"
	"testing"
)

func TestScalePreservesFieldsAndRoundsOnce(t *testing.T) {
	input := Amounts{Price: new(int64(100)), BuyPrice: new(int64(0)), SellPrice: new(int64(300)), Fee: new(int64(-100))}
	factor := big.NewRat(3, 2)
	got, err := Scale(input, factor, 100)
	if err != nil || *got.Price != 200 || *got.BuyPrice != 0 || *got.SellPrice != 400 || *got.Fee != -200 {
		t.Fatal("independent field rounding", got, err)
	}
	if *input.Price != 100 || *input.SellPrice != 300 || *input.Fee != -100 || factor.Cmp(big.NewRat(3, 2)) != 0 {
		t.Fatal("scaling mutated inputs")
	}
	*got.Price = 0
	if *input.Price != 100 {
		t.Fatal("output aliases input")
	}
	input.Price, input.Fee = nil, nil
	got, err = Scale(input, factor, 100)
	if err != nil || got.Price != nil || got.Fee != nil || *got.BuyPrice != 0 || *got.SellPrice != 400 {
		t.Fatal("missing fields were substituted", got, err)
	}
}

func TestScalePrecisionBoundariesAndOverflow(t *testing.T) {
	for _, value := range []int64{math.MinInt64, math.MaxInt64, 9007199254740993} {
		got, err := Scale(Amounts{Price: &value}, big.NewRat(1, 1), 1)
		if err != nil || got.Price == nil || *got.Price != value {
			t.Fatal("identity scaling lost int64 precision", got, err)
		}
	}
	for _, value := range []int64{math.MinInt64, math.MaxInt64} {
		got, err := Scale(Amounts{Price: new(int64(1)), Fee: &value}, big.NewRat(2, 1), 1)
		if !errors.Is(err, ErrAmountOverflow) || !strings.Contains(err.Error(), "fee") || !reflect.DeepEqual(got, Amounts{}) {
			t.Fatal("late overflow returned partial values or lost its field", got, err)
		}
	}
	for _, test := range []struct{ input, want int64 }{{500, 0}, {1500, 2000}, {2500, 2000}, {-500, 0}, {-1500, -2000}} {
		got, err := Scale(Amounts{Price: &test.input}, big.NewRat(1, 1), 1000)
		if err != nil || *got.Price != test.want {
			t.Fatal("nearest-even multiple", test, got, err)
		}
	}
}
