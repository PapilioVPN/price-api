package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
	"github.com/PapilioVPN/price-api/internal/shared/cache"
)

type CredentialsRepository interface {
	GetCredentials(context.Context, int64) (*domain.Credentials, error)
	SetCredentials(context.Context, int64, map[string]string) (*domain.Credentials, error)
}

// Credentials manages named authentication values separately from provider profiles.
type Credentials struct {
	Repository     CredentialsRepository
	Configurations cache.Forgetter
}

func (s Credentials) Get(ctx context.Context, providerID int64) (domain.Credentials, error) {
	if err := validation.ID("provider_id", providerID); err != nil {
		return domain.Credentials{}, err
	}
	return requireCredentials(s.Repository.GetCredentials(ctx, providerID))
}

// Set replaces the whole map; nil explicitly clears credentials.
func (s Credentials) Set(ctx context.Context, providerID int64, values map[string]string) (domain.Credentials, error) {
	if err := validation.ID("provider_id", providerID); err != nil {
		return domain.Credentials{}, err
	}
	if err := validation.Credentials(values); err != nil {
		return domain.Credentials{}, err
	}
	value, err := requireCredentials(s.Repository.SetCredentials(ctx, providerID, values))
	return cache.AfterWrite(ctx, s.Configurations, value, err)
}

func requireCredentials(credentials *domain.Credentials, err error) (domain.Credentials, error) {
	if err != nil {
		return domain.Credentials{}, err
	}
	if credentials == nil {
		return domain.Credentials{}, domain.ErrNotFound
	}
	return *credentials, nil
}
