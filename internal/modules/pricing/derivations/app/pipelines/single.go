// Package pipelines derives prices from released SQL projections and cached source prices.
package pipelines

import (
	"context"
	"strings"
	"time"

	pricedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/app/calculation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
)

type SingleConfigurations interface {
	GetByCode(context.Context, string) (*domain.ExecutionConfiguration, error)
}
type SinglePrices interface {
	GetPrice(context.Context, string) (*pricedomain.Result, error)
	Save(context.Context, pricedomain.Result) error
}
type Single struct {
	Configurations SingleConfigurations
	Prices         SinglePrices
}

func (p Single) Run(ctx context.Context, runID, code string) (pricedomain.Result, error) {
	if err := ctx.Err(); err != nil {
		return pricedomain.Result{}, err
	}
	if p.Configurations == nil || p.Prices == nil || strings.TrimSpace(runID) == "" || strings.TrimSpace(code) == "" {
		return pricedomain.Result{}, domain.ErrInvalidInput
	}
	cfg, err := p.Configurations.GetByCode(ctx, code)
	if err != nil {
		return pricedomain.Result{}, err
	}
	if cfg == nil {
		return pricedomain.Result{}, domain.ErrNotFound
	}
	source, err := p.Prices.GetPrice(ctx, cfg.Configuration.SourceAssetCode)
	if err != nil {
		return pricedomain.Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return pricedomain.Result{}, err
	}
	result := calculation.Calculate(runID, time.Now().UTC(), *cfg, source)
	if err := ctx.Err(); err != nil {
		return result, err
	}
	return result, p.Prices.Save(ctx, result)
}
