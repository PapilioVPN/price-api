package pipelines

import (
	"context"
	"strings"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/calculation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
)

type CollectionConfigurations interface {
	GetByAssetIDs(context.Context, []int64) ([]domain.Configuration, error)
	GetActive(context.Context) ([]domain.Configuration, error)
}

type CollectionStore interface {
	GetPrices(context.Context, []string) (map[string]domain.Result, error)
	SaveMany(context.Context, []domain.Result) error
}

// Collection materializes each phase for the entire set and uses one bulk write.
// It never invokes Single.Run or does storage I/O inside the calculation loop.
// Calculation failures stay in each result without blocking other assets; I/O
// failures are returned and do not imply rollback of submitted Redis commands.
type Collection struct {
	Calculator     *calculation.Calculator
	Configurations CollectionConfigurations
	Quotes         Quotes
	Store          CollectionStore
}

func (p Collection) RunByAssetIDs(ctx context.Context, runID string, ids []int64) ([]domain.Result, error) {
	if err := p.validate(ctx, runID); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if id <= 0 {
			return nil, domain.ErrInvalidInput
		}
	}
	if len(ids) == 0 {
		return []domain.Result{}, nil
	}
	cfgs, err := p.Configurations.GetByAssetIDs(ctx, ids)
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
	if p.Configurations == nil || p.Quotes == nil || p.Store == nil || strings.TrimSpace(runID) == "" {
		return domain.ErrInvalidInput
	}
	return nil
}

func (p Collection) run(ctx context.Context, runID string, cfgs []domain.Configuration) ([]domain.Result, error) {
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
	// Every asset uses this same existing-cache snapshot, irrespective of batch
	// order. This operation does not recursively price exchange-rate dependencies.
	prices, err := p.Store.GetPrices(ctx, inputs.rates)
	if err != nil {
		return nil, err
	}
	results := make([]domain.Result, len(cfgs))
	at := time.Now().UTC()
	for i, cfg := range cfgs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		results[i] = p.Calculator.Calculate(runID, at, cfg, quotes, prices)
	}
	if err := ctx.Err(); err != nil {
		return results, err
	}
	return results, p.Store.SaveMany(ctx, results)
}
