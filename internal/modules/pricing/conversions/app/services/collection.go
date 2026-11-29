package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
)

type CollectionRepository interface {
	GetBySymbolIDs(context.Context, []int64) ([]domain.Conversion, error)
	GetAll(context.Context) ([]domain.Conversion, error)
}

type Collection struct{ Repository CollectionRepository }

// GetBySymbolIDs uses the native set read without per-symbol lookups.
func (s Collection) GetBySymbolIDs(ctx context.Context, ids []int64) ([]domain.Conversion, error) {
	if err := validation.IDs("symbol_ids", ids); err != nil {
		return nil, err
	}
	return s.Repository.GetBySymbolIDs(ctx, ids)
}

func (s Collection) GetAll(ctx context.Context) ([]domain.Conversion, error) {
	return s.Repository.GetAll(ctx)
}
