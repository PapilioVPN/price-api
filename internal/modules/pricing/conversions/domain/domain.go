// Package domain declares per-symbol conversions and their calculation results without I/O.
package domain

import (
	"time"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	"github.com/PapilioVPN/price-api/internal/shared/money"
)

// Conversion describes how one symbol is restated in an asset's unit. Factors
// are exact numeric strings, not float64 or executable formulas. Currency
// conversion uses the named cached asset's price in rials per whole dollar.
// RoundingIncrement is explicit in the target currency's smallest unit.
type Conversion struct {
	SymbolID          int64
	SymbolCode        string
	AssetCode         string
	FromCurrency      symboldomain.Currency
	ToCurrency        symboldomain.Currency
	Multiplier        string
	Divisor           string
	ExchangeRateCode  string
	RoundingIncrement int64
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// ExchangeRate is a materialized input; conversion never fetches or prices it.
type ExchangeRate struct {
	AssetCode  string
	Price      int64
	ObservedAt time.Time
}

// ConversionInput holds unrounded source amounts. Source prices are normalized
// before group selection/aggregation, so rounding an aggregate in the source
// currency cannot lose precision before exchange-rate multiplication.
// The caller retains the original quote's field states and diagnostics.
type ConversionInput struct {
	SymbolCode string
	Currency   symboldomain.Currency
	Amounts    money.Amounts
}

// ConvertedAmounts is one normalization result, not a settled asset price.
type ConvertedAmounts struct {
	AssetCode string
	Currency  symboldomain.Currency
	Amounts   money.Amounts
	Input     ConversionInput
	Trace     ConversionTrace
}

// ConversionTrace, together with Input and Amounts, records the actual conversion
// and rate used. A nil ExchangeRate means no currency conversion was performed.
type ConversionTrace struct {
	Multiplier        string
	Divisor           string
	ExchangeRate      *ExchangeRate
	RoundingIncrement int64
}
