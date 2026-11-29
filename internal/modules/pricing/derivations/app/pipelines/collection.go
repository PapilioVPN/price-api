package pipelines

import (
	"context"
	"strings"
	"time"

	pricedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/app/calculation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
)

type CollectionConfigurations interface {
	GetByCodes(context.Context, []string) ([]domain.ExecutionConfiguration, error)
	GetBySourceCode(context.Context, string) ([]domain.ExecutionConfiguration, error)
	GetBySourceCodes(context.Context, []string) ([]domain.ExecutionConfiguration, error)
	GetActive(context.Context) ([]domain.ExecutionConfiguration, error)
}
type CollectionPrices interface {
	GetPrices(context.Context, []string) (map[string]pricedomain.Result, error)
	SaveMany(context.Context, []pricedomain.Result) error
}
type Collection struct {
	Configurations CollectionConfigurations
	Prices         CollectionPrices
}

func (p Collection) RunByCodes(ctx context.Context, runID string, codes []string) ([]pricedomain.Result, error) {
	if err := p.validate(ctx, runID); err != nil {
		return nil, err
	}
	if len(codes) == 0 {
		return []pricedomain.Result{}, nil
	}
	cfgs, err := p.Configurations.GetByCodes(ctx, codes)
	if err != nil {
		return nil, err
	}
	return p.run(ctx, runID, cfgs)
}
func (p Collection) RunBySourceCode(ctx context.Context, runID, code string) ([]pricedomain.Result, error) {
	if err := p.validate(ctx, runID); err != nil {
		return nil, err
	}
	if strings.TrimSpace(code) == "" {
		return nil, domain.ErrInvalidInput
	}
	cfgs, err := p.Configurations.GetBySourceCode(ctx, code)
	if err != nil {
		return nil, err
	}
	return p.run(ctx, runID, cfgs)
}
func (p Collection) RunBySourceCodes(ctx context.Context, runID string, codes []string) ([]pricedomain.Result, error) {
	if err := p.validate(ctx, runID); err != nil {
		return nil, err
	}
	if len(codes) == 0 {
		return []pricedomain.Result{}, nil
	}
	cfgs, err := p.Configurations.GetBySourceCodes(ctx, codes)
	if err != nil {
		return nil, err
	}
	return p.run(ctx, runID, cfgs)
}
func (p Collection) RunActive(ctx context.Context, runID string) ([]pricedomain.Result, error) {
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
	if p.Configurations == nil || p.Prices == nil || strings.TrimSpace(runID) == "" {
		return domain.ErrInvalidInput
	}
	return nil
}
func (p Collection) run(ctx context.Context, runID string, cfgs []domain.ExecutionConfiguration) ([]pricedomain.Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(cfgs) == 0 {
		return []pricedomain.Result{}, nil
	}
	codes := make([]string, 0, len(cfgs))
	seen := map[string]bool{}
	for _, cfg := range cfgs {
		code := cfg.Configuration.SourceAssetCode
		if !seen[code] {
			seen[code] = true
			codes = append(codes, code)
		}
	}
	prices, err := p.Prices.GetPrices(ctx, codes)
	if err != nil {
		return nil, err
	}
	results := make([]pricedomain.Result, len(cfgs))
	at := time.Now().UTC()
	for i, cfg := range cfgs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var source *pricedomain.Result
		if v, ok := prices[cfg.Configuration.SourceAssetCode]; ok {
			source = &v
		}
		results[i] = calculation.Calculate(runID, at, cfg, source)
	}
	if err := ctx.Err(); err != nil {
		return results, err
	}
	return results, p.Prices.SaveMany(ctx, results)
}
