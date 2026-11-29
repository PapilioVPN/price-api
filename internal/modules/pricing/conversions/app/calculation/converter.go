// Package calculation restates source amounts without storage or network I/O.
package calculation

import (
	"fmt"
	"math/big"
	"strings"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
	"github.com/PapilioVPN/price-api/internal/shared/money"
)

// Converter holds an immutable prepared ratio, reusable across concurrent calls.
// Each call supplies the current rate rather than retaining it in the plan.
type Converter struct {
	policy domain.Conversion
	factor *big.Rat
}

func Prepare(policy domain.Conversion) (*Converter, error) {
	if strings.TrimSpace(policy.SymbolCode) == "" || strings.TrimSpace(policy.AssetCode) == "" {
		return nil, fmt.Errorf("%w: symbol and asset codes are required", domain.ErrInvalidConversion)
	}
	for _, currency := range []symboldomain.Currency{policy.FromCurrency, policy.ToCurrency} {
		if currency != symboldomain.CurrencyRial && currency != symboldomain.CurrencyUSD {
			return nil, fmt.Errorf("%w: unsupported currency %q", domain.ErrInvalidConversion, currency)
		}
	}
	multiplier, ok := new(big.Rat).SetString(policy.Multiplier)
	if !ok || multiplier.Sign() <= 0 {
		return nil, fmt.Errorf("%w: multiplier must be a positive number", domain.ErrInvalidConversion)
	}
	divisor, ok := new(big.Rat).SetString(policy.Divisor)
	if !ok || divisor.Sign() <= 0 {
		return nil, fmt.Errorf("%w: divisor must be a positive number", domain.ErrInvalidConversion)
	}
	if policy.RoundingIncrement <= 0 {
		return nil, fmt.Errorf("%w: rounding increment must be positive", domain.ErrInvalidConversion)
	}
	if policy.FromCurrency != policy.ToCurrency {
		if strings.TrimSpace(policy.ExchangeRateCode) == "" {
			return nil, fmt.Errorf("%w: exchange rate asset code is required", domain.ErrInvalidConversion)
		}
	} else if policy.ExchangeRateCode != "" {
		return nil, fmt.Errorf("%w: same-currency conversion does not use an exchange rate", domain.ErrInvalidConversion)
	}
	return &Converter{policy: policy, factor: new(big.Rat).Quo(multiplier, divisor)}, nil
}

// Convert applies the unit ratio and, where required, a fresh currency rate.
// USD inputs/outputs are cents; the rate is rials per dollar. Each present amount,
// including a monetary fee, is rounded once after the complete conversion.
// Missing fields remain absent and no buy/sell midpoint or spread is invented.
func (c *Converter) Convert(input domain.ConversionInput, rate *domain.ExchangeRate) (domain.ConvertedAmounts, error) {
	if input.SymbolCode != c.policy.SymbolCode || input.Currency != c.policy.FromCurrency {
		return domain.ConvertedAmounts{}, fmt.Errorf("%w: input symbol or currency does not match", domain.ErrInvalidConversion)
	}
	result := domain.ConvertedAmounts{AssetCode: c.policy.AssetCode, Currency: c.policy.ToCurrency, Input: input,
		Trace: domain.ConversionTrace{Multiplier: c.policy.Multiplier, Divisor: c.policy.Divisor,
			RoundingIncrement: c.policy.RoundingIncrement}}
	factor := new(big.Rat).Set(c.factor)
	if c.policy.FromCurrency != c.policy.ToCurrency {
		if rate == nil || rate.Price <= 0 {
			return domain.ConvertedAmounts{}, fmt.Errorf("%w: exchange rate has no positive price", domain.ErrConversionUnavailable)
		}
		if rate.AssetCode != c.policy.ExchangeRateCode {
			return domain.ConvertedAmounts{}, fmt.Errorf("%w: exchange rate asset code does not match", domain.ErrInvalidConversion)
		}
		// Currency denomination, independent of configurable unit/asset factors.
		const centsPerDollar = 100
		if c.policy.FromCurrency == symboldomain.CurrencyUSD {
			factor.Mul(factor, new(big.Rat).SetFrac64(rate.Price, centsPerDollar))
		} else {
			factor.Mul(factor, new(big.Rat).SetFrac64(centsPerDollar, rate.Price))
		}
		used := *rate
		result.Trace.ExchangeRate = &used
	}
	amounts, err := money.Scale(input.Amounts, factor, c.policy.RoundingIncrement)
	if err != nil {
		return domain.ConvertedAmounts{}, fmt.Errorf("%w: %w", domain.ErrAmountOverflow, err)
	}
	result.Amounts = amounts
	return result, nil
}
