// Package services owns login configuration operations independently of execution.
package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
	"github.com/PapilioVPN/price-api/internal/shared/cache"
)

// SingleRepository stores configuration without changing provider credentials.
type SingleRepository interface {
	Save(context.Context, domain.Login) (domain.Login, error)
	GetByProviderID(context.Context, int64) (*domain.Login, error)
	Delete(context.Context, int64) (*domain.Login, error)
}

// Single owns configuration mutations and required-record reads.
type Single struct {
	Repository     SingleRepository
	Configurations cache.Forgetter
}

// Save validates and replaces the complete configuration in one storage operation.
func (s Single) Save(ctx context.Context, providerID int64, input domain.Configuration) (domain.Login, error) {
	if err := validation.ID("provider_id", providerID); err != nil {
		return domain.Login{}, err
	}
	if err := validation.Configuration(input); err != nil {
		return domain.Login{}, err
	}
	value, err := s.Repository.Save(ctx, domain.Login{ProviderID: providerID, IsActive: input.IsActive,
		Inputs: input.Inputs, Steps: input.Steps, Outputs: input.Outputs, AutoLogin: input.AutoLogin})
	return cache.AfterWrite(ctx, s.Configurations, value, err)
}

// GetByProviderID includes inactive configurations and reports ErrNotFound when absent.
func (s Single) GetByProviderID(ctx context.Context, providerID int64) (domain.Login, error) {
	if err := validation.ID("provider_id", providerID); err != nil {
		return domain.Login{}, err
	}
	return requireLogin(s.Repository.GetByProviderID(ctx, providerID))
}

// Delete removes only configuration; stored provider credentials remain available.
func (s Single) Delete(ctx context.Context, providerID int64) (domain.Login, error) {
	if err := validation.ID("provider_id", providerID); err != nil {
		return domain.Login{}, err
	}
	value, err := requireLogin(s.Repository.Delete(ctx, providerID))
	return cache.AfterWrite(ctx, s.Configurations, value, err)
}

func requireLogin(login *domain.Login, err error) (domain.Login, error) {
	if err != nil {
		return domain.Login{}, err
	}
	if login == nil {
		return domain.Login{}, domain.ErrNotFound
	}
	return *login, nil
}
