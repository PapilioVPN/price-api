// Package services manages conversion definitions independently of their execution.
package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/app/calculation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
	"github.com/PapilioVPN/price-api/internal/shared/cache"
)

type SingleRepository interface {
	Save(context.Context, domain.Conversion) (domain.Conversion, error)
	GetBySymbolID(context.Context, int64) (*domain.Conversion, error)
	Delete(context.Context, int64) (*domain.Conversion, error)
	GetSymbol(context.Context, int64) (*domain.ConversionSymbol, error)
	ExchangeRateExists(context.Context, string) (bool, error)
}

type Single struct {
	Repository     SingleRepository
	Configurations cache.Forgetter
}

// Save validates a complete replacement against current symbol context and the
// referenced rate asset. It never fetches a quote or calculates an asset price.
func (s Single) Save(ctx context.Context, symbolID int64, input domain.Configuration) (domain.Conversion, error) {
	if err := validation.ID("symbol_id", symbolID); err != nil {
		return domain.Conversion{}, err
	}
	if err := validation.Configuration(input); err != nil {
		return domain.Conversion{}, err
	}
	symbol, err := s.Repository.GetSymbol(ctx, symbolID)
	if err != nil {
		return domain.Conversion{}, err
	}
	if symbol == nil {
		return domain.Conversion{}, domain.ErrSymbolNotFound
	}
	value := domain.Conversion{SymbolID: symbolID, SymbolCode: symbol.Code, AssetCode: symbol.AssetCode,
		FromCurrency: symbol.Currency, ToCurrency: input.ToCurrency, Multiplier: input.Multiplier,
		Divisor: input.Divisor, ExchangeRateCode: input.ExchangeRateCode, RoundingIncrement: input.RoundingIncrement}
	if _, err := calculation.Prepare(value); err != nil {
		return domain.Conversion{}, &domain.ValidationError{Field: "conversion", Cause: err}
	}
	if value.ExchangeRateCode != "" {
		exists, err := s.Repository.ExchangeRateExists(ctx, value.ExchangeRateCode)
		if err != nil {
			return domain.Conversion{}, err
		}
		if !exists {
			return domain.Conversion{}, domain.ErrExchangeRateNotFound
		}
	}
	saved, err := s.Repository.Save(ctx, value)
	return cache.AfterWrite(ctx, s.Configurations, saved, err)
}

func (s Single) GetBySymbolID(ctx context.Context, symbolID int64) (domain.Conversion, error) {
	if err := validation.ID("symbol_id", symbolID); err != nil {
		return domain.Conversion{}, err
	}
	return require(s.Repository.GetBySymbolID(ctx, symbolID))
}

func (s Single) Delete(ctx context.Context, symbolID int64) (domain.Conversion, error) {
	if err := validation.ID("symbol_id", symbolID); err != nil {
		return domain.Conversion{}, err
	}
	value, err := require(s.Repository.Delete(ctx, symbolID))
	return cache.AfterWrite(ctx, s.Configurations, value, err)
}

func require(value *domain.Conversion, err error) (domain.Conversion, error) {
	if err != nil {
		return domain.Conversion{}, err
	}
	if value == nil {
		return domain.Conversion{}, domain.ErrNotFound
	}
	return *value, nil
}
