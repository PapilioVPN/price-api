package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
)

type CollectionRepository interface {
	GetByCodes(context.Context, []string) ([]domain.Settings, error)
	GetAll(context.Context) ([]domain.Settings, error)
}

type Collection struct{ Repository CollectionRepository }

// GetByCodes preserves native set semantics, including omitted misses/duplicates.
func (s Collection) GetByCodes(ctx context.Context, codes []string) ([]domain.Settings, error) {
	if err := validation.Codes("bubble_codes", codes); err != nil {
		return nil, err
	}
	return s.Repository.GetByCodes(ctx, codes)
}

// GetAll reads the complete saved snapshot without per-record catalog lookups.
func (s Collection) GetAll(ctx context.Context) ([]domain.Settings, error) {
	return s.Repository.GetAll(ctx)
}
