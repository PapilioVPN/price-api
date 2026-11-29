package domain

import symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"

// Configuration replaces the complete conversion for a symbol. An empty
// ExchangeRateCode clears the optional rate reference. Catalog context is read-only.
type Configuration struct {
	ToCurrency        symboldomain.Currency
	Multiplier        string
	Divisor           string
	ExchangeRateCode  string
	RoundingIncrement int64
}

// ConversionSymbol is the minimal authoritative context needed to validate a conversion.
type ConversionSymbol struct {
	ID        int64
	Code      string
	AssetCode string
	Currency  symboldomain.Currency
}
