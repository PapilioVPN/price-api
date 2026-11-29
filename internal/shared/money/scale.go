package money

import (
	"errors"
	"fmt"
	"math/big"

	"github.com/PapilioVPN/price-api/internal/shared/integer"
)

var ErrAmountOverflow = errors.New("scaled amount exceeds int64")

// Scale applies an exact factor to each present field, then rounds once to the
// nearest increment, choosing the even multiple at a tie. Callers supply a
// non-nil factor and positive increment. Inputs are unchanged; any overflow
// returns no partial amounts and identifies the failed field.
func Scale(input Amounts, factor *big.Rat, increment int64) (Amounts, error) {
	var result Amounts
	quantum := big.NewInt(increment)
	for _, field := range []struct {
		name   string
		input  *int64
		output **int64
	}{
		{"price", input.Price, &result.Price},
		{"buy_price", input.BuyPrice, &result.BuyPrice},
		{"sell_price", input.SellPrice, &result.SellPrice},
		{"fee", input.Fee, &result.Fee},
	} {
		if field.input == nil {
			continue
		}
		amount := new(big.Rat).Mul(new(big.Rat).SetInt64(*field.input), factor)
		amount.Quo(amount, new(big.Rat).SetInt(quantum))
		rounded := integer.Round(amount)
		rounded.Mul(rounded, quantum)
		if !rounded.IsInt64() {
			return Amounts{}, fmt.Errorf("%w: %s", ErrAmountOverflow, field.name)
		}
		value := rounded.Int64()
		*field.output = &value
	}
	return result, nil
}
