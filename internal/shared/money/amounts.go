// Package money declares monetary amounts shared by pricing and conversions.
package money

// Amounts uses the caller's declared smallest currency unit. A nil value means
// absent; no field substitutes for another and zero remains a present value.
type Amounts struct {
	Price     *int64
	BuyPrice  *int64
	SellPrice *int64
	Fee       *int64
}
