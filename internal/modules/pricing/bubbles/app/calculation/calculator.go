// Package calculation values bubbles from materialized configuration and cache snapshots without I/O.
package calculation

import (
	"math/big"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	assetcalculation "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/calculation"
	calculatordomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

// Calculator shares prepared symbol conversions across bubble runs.
type Calculator struct{ Assets *assetcalculation.Calculator }

func (c Calculator) Calculate(runID string, at time.Time, settings domain.Settings, cfg calculatordomain.Configuration,
	quotes map[string][]enginedomain.Quote, prices map[string]calculatordomain.Result) domain.Result {
	return calculate(runID, at, settings, cfg, quotes, prices, c.Assets)
}

// Calculate uses only the configured reference symbols from the current eligible
// asset configuration. Conversion, provider voting and group fallback belong to
// calculator; the domestic price and exchange rates come from prices unchanged.
// Inputs are treated as immutable. This operation never calculates a rate asset
// or publishes its reference as the final domestic asset price.
func Calculate(runID string, at time.Time, settings domain.Settings, cfg calculatordomain.Configuration,
	quotes map[string][]enginedomain.Quote, prices map[string]calculatordomain.Result) domain.Result {
	return calculate(runID, at, settings, cfg, quotes, prices, nil)
}

func calculate(runID string, at time.Time, settings domain.Settings, cfg calculatordomain.Configuration,
	quotes map[string][]enginedomain.Quote, prices map[string]calculatordomain.Result, assets *assetcalculation.Calculator) domain.Result {
	result := domain.Result{RunID: runID, BubbleCode: settings.BubbleCode, CalculatedAt: at,
		Status: domain.StatusUnavailable, Settings: settings}
	asset, found := prices[settings.BubbleCode]
	if found {
		result.Asset = &asset
	}
	if cfg.AssetCode != settings.BubbleCode || settings.BubbleCode == "" {
		result.Status = domain.StatusError
		result.Error = &domain.Failure{Kind: "invalid_configuration", Message: "reference configuration belongs to a different asset"}
		return result
	}

	selected := make(map[string]struct{}, len(settings.SymbolCodes))
	for _, code := range settings.SymbolCodes {
		selected[code] = struct{}{}
	}
	referenceConfig := calculatordomain.Configuration{AssetID: cfg.AssetID, AssetCode: cfg.AssetCode,
		Aggregation: settings.Aggregation, GroupPriorities: settings.GroupPriorities}
	for _, symbol := range cfg.Symbols {
		if _, included := selected[symbol.Code]; included {
			referenceConfig.Symbols = append(referenceConfig.Symbols, symbol)
		}
	}
	reference := assets.Calculate(runID, at, referenceConfig, quotes, prices)
	result.Reference = &reference
	if !found || asset.AssetCode != settings.BubbleCode || asset.Status != calculatordomain.StatusSuccess || asset.Amounts.Price == nil {
		result.Error = &domain.Failure{Kind: "asset_price_unavailable", Message: "cached asset has no successful price"}
		return result
	}
	result.Currency = asset.Currency
	if reference.Status == calculatordomain.StatusError {
		result.Status = domain.StatusError
		result.Error = &domain.Failure{Kind: "reference_error", Message: "reference price calculation failed"}
		return result
	}
	if reference.Status != calculatordomain.StatusSuccess || reference.Amounts.Price == nil {
		result.Error = &domain.Failure{Kind: "reference_price_unavailable", Message: "configured reference has no valid price"}
		return result
	}
	if asset.Currency != reference.Currency {
		result.Status = domain.StatusError
		result.Error = &domain.Failure{Kind: "currency_mismatch", Message: "asset and reference prices use different currencies"}
		return result
	}

	difference := new(big.Int).Sub(big.NewInt(*asset.Amounts.Price), big.NewInt(*reference.Amounts.Price))
	if !difference.IsInt64() {
		result.Status = domain.StatusError
		result.Error = &domain.Failure{Kind: "amount_overflow", Message: "bubble price exceeds int64"}
		return result
	}
	price := difference.Int64()
	result.Price, result.Status = &price, domain.StatusSuccess
	return result
}
