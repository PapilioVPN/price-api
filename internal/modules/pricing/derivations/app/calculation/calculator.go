// Package calculation derives asset amounts from materialized cache snapshots without I/O.
package calculation

import (
	"math/big"
	"strings"
	"time"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	pricedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
	"github.com/PapilioVPN/price-api/internal/shared/money"
)

// Calculate scales each available monetary field without substituting missing
// fields. Currency and observation time come from the successful source snapshot;
// no age limit, quote fetch or recursive dependency calculation is performed.
// The definition, complete source provenance and original amounts remain in the
// trace. Materialized inputs are immutable and output amounts do not alias them.
func Calculate(runID string, at time.Time, cfg domain.ExecutionConfiguration, source *pricedomain.Result) pricedomain.Result {
	policy := cfg.Configuration
	trace := &pricedomain.DerivationTrace{Configuration: policy}
	result := pricedomain.Result{RunID: runID, AssetID: cfg.AssetID, AssetCode: policy.AssetCode,
		CalculatedAt: at, Status: pricedomain.StatusUnavailable, Derivation: trace, Decisions: []pricedomain.QuoteDecision{}}
	if source != nil {
		snapshot := *source
		trace.Source = &snapshot
		result.Currency, result.ObservedAt = source.Currency, source.ObservedAt
	}
	multiplier, multiplyOK := new(big.Rat).SetString(policy.Multiplier)
	divisor, divideOK := new(big.Rat).SetString(policy.Divisor)
	if cfg.AssetID <= 0 || strings.TrimSpace(policy.AssetCode) == "" || strings.TrimSpace(policy.SourceAssetCode) == "" ||
		policy.AssetCode == policy.SourceAssetCode || !multiplyOK || !divideOK || multiplier.Sign() <= 0 || divisor.Sign() <= 0 || policy.RoundingIncrement <= 0 {
		result.Status = pricedomain.StatusError
		result.Error = &pricedomain.Failure{Kind: "invalid_configuration", Message: "asset derivation configuration is invalid"}
		return result
	}
	if source == nil || source.AssetCode != policy.SourceAssetCode || source.Status != pricedomain.StatusSuccess || source.Error != nil ||
		(source.Amounts.Price == nil && source.Amounts.BuyPrice == nil && source.Amounts.SellPrice == nil) {
		result.Error = &pricedomain.Failure{Kind: "source_price_unavailable", Message: "cached source asset has no successful price amounts"}
		return result
	}
	if source.Currency != symboldomain.CurrencyRial && source.Currency != symboldomain.CurrencyUSD {
		result.Status = pricedomain.StatusError
		result.Error = &pricedomain.Failure{Kind: "invalid_source_currency", Message: "cached source currency is unsupported"}
		return result
	}
	// A cached dependency must not lead back to the destination's previous price.
	for parent := source; parent != nil; {
		if parent.AssetCode == policy.AssetCode {
			result.Status = pricedomain.StatusError
			result.Error = &pricedomain.Failure{Kind: "circular_dependency", Message: "cached source depends on the destination asset"}
			return result
		}
		if parent.Derivation == nil {
			break
		}
		parent = parent.Derivation.Source
	}
	amounts, err := money.Scale(source.Amounts, new(big.Rat).Quo(multiplier, divisor), policy.RoundingIncrement)
	if err != nil {
		result.Status = pricedomain.StatusError
		result.Error = &pricedomain.Failure{Kind: "amount_overflow", Message: err.Error()}
		return result
	}
	result.Amounts, result.Status = amounts, pricedomain.StatusSuccess
	return result
}
