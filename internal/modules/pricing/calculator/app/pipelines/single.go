// Package pipelines coordinates configuration reads, cached inputs and calculator persistence.
package pipelines

import (
	"context"
	"strings"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/calculation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

type SingleConfigurations interface {
	GetByAssetID(context.Context, int64) (*domain.Configuration, error)
}

type Quotes interface {
	GetQuotesBySymbolCodes(context.Context, []string) (map[string][]enginedomain.Quote, error)
}

type SingleStore interface {
	GetPrices(context.Context, []string) (map[string]domain.Result, error)
	Save(context.Context, domain.Result) error
}

// Single reads one asset aggregate. All its child symbols and rate dependencies
// are read as native sets, without calculating missing dependencies or fetching HTTP.
type Single struct {
	Calculator     *calculation.Calculator
	Configurations SingleConfigurations
	Quotes         Quotes
	Store          SingleStore
}

// Run returns a nil error once the attempt is stored, including an unavailable
// calculation described by Result.Status/Error. An I/O error remains an error;
// a write failure also returns the attempted result and does not imply rollback.
func (p Single) Run(ctx context.Context, runID string, assetID int64) (domain.Result, error) {
	cfg, err := p.configuration(ctx, runID, assetID)
	if err != nil {
		return domain.Result{}, err
	}
	if cfg == nil {
		return domain.Result{}, domain.ErrNotFound
	}
	return p.calculate(ctx, runID, *cfg)
}

// RunScheduled rechecks eligibility before reading quotes or writing a result.
// A nil result means the queued tick no longer has an enabled configuration.
func (p Single) RunScheduled(ctx context.Context, runID string, assetID int64) (*domain.Result, error) {
	cfg, err := p.configuration(ctx, runID, assetID)
	if err != nil {
		return nil, err
	}
	if cfg == nil || !cfg.ScheduleEnabled {
		return nil, nil
	}
	result, err := p.calculate(ctx, runID, *cfg)
	return &result, err
}

func (p Single) configuration(ctx context.Context, runID string, assetID int64) (*domain.Configuration, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p.Configurations == nil || p.Quotes == nil || p.Store == nil || assetID <= 0 || strings.TrimSpace(runID) == "" {
		return nil, domain.ErrInvalidInput
	}
	return p.Configurations.GetByAssetID(ctx, assetID)
}

func (p Single) calculate(ctx context.Context, runID string, cfg domain.Configuration) (domain.Result, error) {
	inputs := newInputCodes()
	inputs.add(cfg)
	quotes, err := p.Quotes.GetQuotesBySymbolCodes(ctx, inputs.symbols)
	if err != nil {
		return domain.Result{}, err
	}
	prices, err := p.Store.GetPrices(ctx, inputs.rates)
	if err != nil {
		return domain.Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return domain.Result{}, err
	}
	result := p.Calculator.Calculate(runID, time.Now().UTC(), cfg, quotes, prices)
	if err := ctx.Err(); err != nil {
		return result, err
	}
	return result, p.Store.Save(ctx, result)
}
