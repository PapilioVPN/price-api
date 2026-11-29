// Package httpapi exposes conversion configuration through explicit HTTP contracts.
package httpapi

import (
	"errors"
	"time"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
)

type SaveRequest struct {
	ToCurrency        symboldomain.Currency `json:"to_currency"`
	Multiplier        string                `json:"multiplier"`
	Divisor           string                `json:"divisor"`
	ExchangeRateCode  string                `json:"exchange_rate_code"`
	RoundingIncrement *int64                `json:"rounding_increment"`
}

type Response struct {
	SymbolID          int64                 `json:"symbol_id"`
	SymbolCode        string                `json:"symbol_code"`
	AssetCode         string                `json:"asset_code"`
	FromCurrency      symboldomain.Currency `json:"from_currency"`
	ToCurrency        symboldomain.Currency `json:"to_currency"`
	Multiplier        string                `json:"multiplier"`
	Divisor           string                `json:"divisor"`
	ExchangeRateCode  string                `json:"exchange_rate_code"`
	RoundingIncrement int64                 `json:"rounding_increment"`
	CreatedAt         time.Time             `json:"created_at"`
	UpdatedAt         time.Time             `json:"updated_at"`
}

func (r SaveRequest) configuration() (domain.Configuration, error) {
	if r.RoundingIncrement == nil {
		return domain.Configuration{}, &domain.ValidationError{Field: "rounding_increment", Cause: errors.New("an explicit non-null value is required")}
	}
	return domain.Configuration{ToCurrency: r.ToCurrency, Multiplier: r.Multiplier, Divisor: r.Divisor,
		ExchangeRateCode: r.ExchangeRateCode, RoundingIncrement: *r.RoundingIncrement}, nil
}

func response(value domain.Conversion) Response {
	return Response{SymbolID: value.SymbolID, SymbolCode: value.SymbolCode, AssetCode: value.AssetCode,
		FromCurrency: value.FromCurrency, ToCurrency: value.ToCurrency, Multiplier: value.Multiplier,
		Divisor: value.Divisor, ExchangeRateCode: value.ExchangeRateCode, RoundingIncrement: value.RoundingIncrement,
		CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt}
}

func responses(values []domain.Conversion) []Response {
	items := make([]Response, len(values))
	for i, value := range values {
		items[i] = response(value)
	}
	return items
}
