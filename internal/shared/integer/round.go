// Package integer provides exact integer arithmetic shared by pricing policies.
package integer

import "math/big"

// Round rounds an exact rational to the nearest integer, choosing the even
// integer at a tie. It does not mutate value and does not restrict the result
// to int64; each monetary owner checks its result after applying its own units.
func Round(value *big.Rat) *big.Int {
	var whole, remainder, twice big.Int
	whole.QuoRem(value.Num(), value.Denom(), &remainder)
	twice.Lsh(twice.Abs(&remainder), 1)
	comparison := twice.Cmp(value.Denom())
	if comparison > 0 || (comparison == 0 && whole.Bit(0) != 0) {
		whole.Add(&whole, big.NewInt(int64(value.Sign())))
	}
	return &whole
}
