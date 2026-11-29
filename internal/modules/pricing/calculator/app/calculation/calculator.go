// Package calculation normalizes cached observations and selects an asset price without I/O.
package calculation

import (
	"errors"
	"time"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/selection"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	conversion "github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/app/calculation"
	conversiondomain "github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

// Calculator owns reusable immutable conversion plans. Do not copy after use.
type Calculator struct{ conversions conversion.Preparer }

func (c *Calculator) Calculate(runID string, at time.Time, cfg domain.Configuration, quotes map[string][]enginedomain.Quote, prices map[string]domain.Result) domain.Result {
	if c == nil {
		return Calculate(runID, at, cfg, quotes, prices)
	}
	return calculate(runID, at, cfg, quotes, prices, c.conversions.Prepare)
}

// Calculate uses materialized configuration and current caches. It does not
// calculate a missing exchange-rate asset or invent an identity conversion.
func Calculate(runID string, at time.Time, cfg domain.Configuration, quotes map[string][]enginedomain.Quote, prices map[string]domain.Result) domain.Result {
	return calculate(runID, at, cfg, quotes, prices, conversion.Prepare)
}

func calculate(runID string, at time.Time, cfg domain.Configuration, quotes map[string][]enginedomain.Quote, prices map[string]domain.Result, prepare func(conversiondomain.Conversion) (*conversion.Converter, error)) domain.Result {
	result := domain.Result{RunID: runID, AssetID: cfg.AssetID, AssetCode: cfg.AssetCode,
		CalculatedAt: at, Status: domain.StatusUnavailable, Aggregation: cfg.Aggregation,
		GroupPriorities: cfg.GroupPriorities, Decisions: []domain.QuoteDecision{}}
	conflictingCurrency := false
	for _, symbol := range cfg.Symbols {
		var converter *conversion.Converter
		var rate *conversiondomain.ExchangeRate
		var failure *domain.Failure
		if symbol.Conversion == nil {
			failure = &domain.Failure{Kind: "missing_conversion", Message: "symbol conversion is not configured"}
		} else {
			policy := *symbol.Conversion
			if result.Currency == "" {
				result.Currency = policy.ToCurrency
			}
			if result.Currency != policy.ToCurrency {
				conflictingCurrency = true
			}
			var err error
			converter, err = prepare(policy)
			if err != nil || policy.SymbolCode != symbol.Code || policy.AssetCode != cfg.AssetCode || policy.FromCurrency != symbol.Currency {
				failure = &domain.Failure{Kind: "invalid_conversion", Message: "symbol conversion does not match current configuration"}
			} else if policy.ExchangeRateCode != "" {
				cached, found := prices[policy.ExchangeRateCode]
				if !found || cached.AssetCode != policy.ExchangeRateCode || cached.Status != domain.StatusSuccess ||
					cached.Currency != symboldomain.CurrencyRial || cached.Amounts.Price == nil || *cached.Amounts.Price <= 0 {
					failure = &domain.Failure{Kind: "exchange_rate_unavailable", Message: "cached exchange-rate asset has no valid rial price"}
				} else {
					rate = &conversiondomain.ExchangeRate{AssetCode: cached.AssetCode, Price: *cached.Amounts.Price, ObservedAt: cached.ObservedAt}
				}
			}
		}
		eligible := make(map[string]domain.ExtractorIdentity, len(symbol.Extractors))
		for _, extractor := range symbol.Extractors {
			eligible[extractor.ExtractorCode] = extractor
		}
		for _, quote := range quotes[symbol.Code] {
			decision := domain.QuoteDecision{Quote: quote, ConversionPolicy: symbol.Conversion}
			identity, found := eligible[quote.ExtractorCode]
			switch {
			case !found || identity.FetcherCode != quote.FetcherCode || identity.ProviderCode != quote.ProviderCode || identity.GroupCode != quote.GroupCode || quote.SymbolCode != symbol.Code:
				decision.Reason = domain.ReasonConfigurationMismatch
			case quote.Currency != symbol.Currency:
				decision.Reason = domain.ReasonCurrencyMismatch
			case failure != nil:
				decision.Reason, decision.Error = domain.ReasonConversionUnavailable, failure
			default:
				converted, err := converter.Convert(conversiondomain.ConversionInput{SymbolCode: quote.SymbolCode,
					Currency: quote.Currency, Amounts: selection.AvailableAmounts(quote.Fields)}, rate)
				if err != nil {
					kind := "invalid_conversion"
					if errors.Is(err, conversiondomain.ErrAmountOverflow) {
						kind = "amount_overflow"
					}
					decision.Reason = domain.ReasonConversionUnavailable
					decision.Error = &domain.Failure{Kind: kind, Message: err.Error()}
				} else {
					decision.Conversion = &converted
				}
			}
			result.Decisions = append(result.Decisions, decision)
		}
	}
	if conflictingCurrency {
		result.Status = domain.StatusError
		result.Error = &domain.Failure{Kind: "currency_conflict", Message: "asset symbols have different target currencies"}
		return result
	}
	selected, err := selection.SelectAsset(domain.AssetPolicy{AssetCode: cfg.AssetCode, Currency: result.Currency,
		Aggregation: cfg.Aggregation, GroupPriorities: cfg.GroupPriorities}, result.Decisions)
	if err != nil {
		result.Status, result.Error = domain.StatusError, &domain.Failure{Kind: "invalid_configuration", Message: err.Error()}
		return result
	}
	result.GroupCode, result.Amounts, result.ObservedAt, result.Decisions = selected.GroupCode, selected.Amounts, selected.ObservedAt, selected.Decisions
	if selected.GroupCode == "" {
		result.Error = &domain.Failure{Kind: "no_valid_quote", Message: "configured groups have no valid normalized quote"}
	} else {
		result.Status = domain.StatusSuccess
	}
	return result
}
