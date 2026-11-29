package integer

import (
	"math/big"
	"testing"
)

func TestRoundPreservesExactValuesAndEvenTies(t *testing.T) {
	for _, test := range []struct{ input, want string }{
		{"0", "0"}, {"1/3", "0"}, {"2/3", "1"}, {"-1/3", "0"}, {"-2/3", "-1"},
		{"1/2", "0"}, {"3/2", "2"}, {"5/2", "2"}, {"7/2", "4"},
		{"-1/2", "0"}, {"-3/2", "-2"}, {"-5/2", "-2"}, {"-7/2", "-4"},
		{"9007199254740993", "9007199254740993"},
		{"18446744073709551615/2", "9223372036854775808"},
		{"-18446744073709551617/2", "-9223372036854775808"},
	} {
		t.Run(test.input, func(t *testing.T) {
			value, ok := new(big.Rat).SetString(test.input)
			if !ok {
				t.Fatal("invalid fixture")
			}
			before := value.RatString()
			got := Round(value)
			if got.String() != test.want || value.RatString() != before {
				t.Fatalf("round(%s) = %s, want %s; input now %s", before, got, test.want, value)
			}
			got.SetInt64(0)
			if value.RatString() != before {
				t.Fatal("result aliases input")
			}
		})
	}
}
