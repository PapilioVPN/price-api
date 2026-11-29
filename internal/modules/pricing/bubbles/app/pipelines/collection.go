package pipelines

import (
	"context"
	"strings"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/calculation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
)

type CollectionConfigurations interface {
	GetByCodes(context.Context, []string) ([]domain.ExecutionConfiguration, error)
	GetActive(context.Context) ([]domain.ExecutionConfiguration, error)
}

type CollectionStore interface {
	SaveMany(context.Context, []domain.Result) error
}

// Collection uses native set reads and one bulk write, without storage I/O in
// the calculation loop. Each bubble uses the same existing asset/rate snapshot.
type Collection struct {
	Calculator     calculation.Calculator
	Configurations CollectionConfigurations
	Quotes         Quotes
	Prices         AssetPrices
	Store          CollectionStore
}

func (p Collection) RunByCodes(ctx context.Context, runID string, codes []string) ([]domain.Result, error) {
	if err := p.validate(ctx, runID); err != nil {
		return nil, err
	}
	for _, code := range codes {
		if strings.TrimSpace(code) == "" {
			return nil, domain.ErrInvalidRun
		}
	}
	if len(codes) == 0 {
		return []domain.Result{}, nil
	}
	cfgs, err := p.Configurations.GetByCodes(ctx, codes)
	if err != nil {
		return nil, err
	}
	return p.run(ctx, runID, cfgs)
}

func (p Collection) RunActive(ctx context.Context, runID string) ([]domain.Result, error) {
	if err := p.validate(ctx, runID); err != nil {
		return nil, err
	}
	cfgs, err := p.Configurations.GetActive(ctx)
	if err != nil {
		return nil, err
	}
	return p.run(ctx, runID, cfgs)
}

func (p Collection) validate(ctx context.Context, runID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if p.Configurations == nil || p.Quotes == nil || p.Prices == nil || p.Store == nil || strings.TrimSpace(runID) == "" {
		return domain.ErrInvalidRun
	}
	return nil
}

func (p Collection) run(ctx context.Context, runID string, cfgs []domain.ExecutionConfiguration) ([]domain.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(cfgs) == 0 {
		return []domain.Result{}, nil
	}
	inputs := newInputCodes()
	for _, cfg := range cfgs {
		inputs.add(cfg)
	}
	quotes, err := p.Quotes.GetQuotesBySymbolCodes(ctx, inputs.symbols)
	if err != nil {
		return nil, err
	}
	prices, err := p.Prices.GetPrices(ctx, inputs.assets)
	if err != nil {
		return nil, err
	}
	results := make([]domain.Result, len(cfgs))
	at := time.Now().UTC()
	for i, cfg := range cfgs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		results[i] = p.Calculator.Calculate(runID, at, cfg.Settings, cfg.Reference, quotes, prices)
	}
	if err := ctx.Err(); err != nil {
		return results, err
	}
	return results, p.Store.SaveMany(ctx, results)
}
