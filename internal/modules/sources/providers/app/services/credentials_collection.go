package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
)

type CredentialCollectionRepository interface {
	GetCredentialsByProviderIDs(context.Context, []int64) ([]domain.Credentials, error)
}

type CredentialCollection struct {
	Repository CredentialCollectionRepository
}

func (s CredentialCollection) GetByProviderIDs(ctx context.Context, providerIDs []int64) ([]domain.Credentials, error) {
	if err := validation.IDs("provider_ids", providerIDs); err != nil {
		return nil, err
	}
	return s.Repository.GetCredentialsByProviderIDs(ctx, providerIDs)
}
