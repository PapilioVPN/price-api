package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
)

type PublicCatalog interface {
	Exists(context.Context, string) (bool, error)
	Codes(context.Context) ([]string, error)
}

type PriceReader interface {
	GetPriceSnapshot(context.Context, string) (*domain.PriceSnapshot, error)
}
type PricesReader interface {
	GetPriceSnapshots(context.Context, []string) (map[string]domain.PriceSnapshot, error)
}

type PublicSingle struct {
	Catalog PublicCatalog
	Prices  PriceReader
}
type PublicCollection struct {
	Catalog PublicCatalog
	Prices  PricesReader
}

func (q PublicSingle) Get(ctx context.Context, code string) (*domain.PriceSnapshot, error) {
	visible, err := q.Catalog.Exists(ctx, code)
	if err != nil || !visible {
		return nil, err
	}
	return q.Prices.GetPriceSnapshot(ctx, code)
}

// All performs one catalog set read and one native Redis HMGET, without N+1.
func (q PublicCollection) All(ctx context.Context) (map[string]domain.PriceSnapshot, error) {
	codes, err := q.Catalog.Codes(ctx)
	if err != nil {
		return nil, err
	}
	return q.Prices.GetPriceSnapshots(ctx, codes)
}
