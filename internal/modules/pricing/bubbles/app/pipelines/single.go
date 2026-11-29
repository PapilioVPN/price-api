// Package pipelines coordinates materialized bubble configuration, cached inputs and valuation storage.
package pipelines

import (
	"context"
	"strings"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/calculation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	calculatordomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

type SingleConfigurations interface {
	GetByCode(context.Context, string) (*domain.ExecutionConfiguration, error)
}

type Quotes interface {
	GetQuotesBySymbolCodes(context.Context, []string) (map[string][]enginedomain.Quote, error)
}

type AssetPrices interface {
	GetPrices(context.Context, []string) (map[string]calculatordomain.Result, error)
}

type SingleStore interface {
	Save(context.Context, domain.Result) error
}

type Single struct {
	Calculator     calculation.Calculator
	Configurations SingleConfigurations
	Quotes         Quotes
	Prices         AssetPrices
	Store          SingleStore
}

// Run stores unavailable/error calculations as attempts. Coordination failures
// remain errors; a write failure also returns the attempted result, without a replay.
func (p Single) Run(ctx context.Context, runID, code string) (domain.Result, error) {
	if err := ctx.Err(); err != nil {
		return domain.Result{}, err
	}
	if p.Configurations == nil || p.Quotes == nil || p.Prices == nil || p.Store == nil ||
		strings.TrimSpace(runID) == "" || strings.TrimSpace(code) == "" {
		return domain.Result{}, domain.ErrInvalidRun
	}
	cfg, err := p.Configurations.GetByCode(ctx, code)
	if err != nil {
		return domain.Result{}, err
	}
	if cfg == nil {
		return domain.Result{}, domain.ErrNotFound
	}
	inputs := newInputCodes()
	inputs.add(*cfg)
	quotes, err := p.Quotes.GetQuotesBySymbolCodes(ctx, inputs.symbols)
	if err != nil {
		return domain.Result{}, err
	}
	prices, err := p.Prices.GetPrices(ctx, inputs.assets)
	if err != nil {
		return domain.Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return domain.Result{}, err
	}
	result := p.Calculator.Calculate(runID, time.Now().UTC(), cfg.Settings, cfg.Reference, quotes, prices)
	if err := ctx.Err(); err != nil {
		return result, err
	}
	return result, p.Store.Save(ctx, result)
}
