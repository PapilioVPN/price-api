package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
)

type CollectionRepository interface {
	GetByProviderIDs(context.Context, []int64) ([]domain.Login, error)
}

type Collection struct{ Repository CollectionRepository }

// GetByProviderIDs uses the native set read, omitting missing and duplicate IDs.
func (s Collection) GetByProviderIDs(ctx context.Context, providerIDs []int64) ([]domain.Login, error) {
	if err := validation.IDs("provider_ids", providerIDs); err != nil {
		return nil, err
	}
	return s.Repository.GetByProviderIDs(ctx, providerIDs)
}
