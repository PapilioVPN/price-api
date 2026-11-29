// Package services validates and executes provider operations.
// Single and Collection declare their storage contracts beside their consumers.
package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
	"github.com/PapilioVPN/price-api/internal/shared/cache"
)

// SingleRepository persists individual providers in the caller's transaction.
// Missing reads, patches and deletes return nil; native error causes remain intact.
type SingleRepository interface {
	Create(context.Context, string, domain.Profile) (domain.Provider, error)
	GetByID(context.Context, int64) (*domain.Provider, error)
	GetByCode(context.Context, string) (*domain.Provider, error)
	Patch(context.Context, int64, domain.Changes) (*domain.Provider, error)
	Delete(context.Context, int64) (*domain.Provider, error)
}

// Single owns individual provider definitions and required-record behavior.
type Single struct {
	Repository     SingleRepository
	Configurations cache.Forgetter
}

// Create defaults omitted activity to true.
// Storage enforces group existence without a separate lookup.
func (s Single) Create(ctx context.Context, input domain.CreateInput) (domain.Provider, error) {
	if err := validation.Create(input); err != nil {
		return domain.Provider{}, err
	}
	active := true
	if input.IsActive.IsSpecified() {
		active = input.IsActive.GetOrEmpty()
	}
	value, err := s.Repository.Create(ctx, input.Code, domain.Profile{
		GroupID: input.GroupID, Title: input.Title, IsActive: active,
		WebsiteURL: input.WebsiteURL, IconURL: input.IconURL, Color: input.Color,
	})
	return cache.AfterWrite(ctx, s.Configurations, value, err)
}

// GetByID includes inactive providers and returns ErrNotFound when absent.
func (s Single) GetByID(ctx context.Context, id int64) (domain.Provider, error) {
	if err := validation.ID("id", id); err != nil {
		return domain.Provider{}, err
	}
	return requireProvider(s.Repository.GetByID(ctx, id))
}

// GetByCode matches exact case-sensitive codes, including inactive providers.
func (s Single) GetByCode(ctx context.Context, code string) (domain.Provider, error) {
	if err := validation.Code("code", code); err != nil {
		return domain.Provider{}, err
	}
	return requireProvider(s.Repository.GetByCode(ctx, code))
}

// Update applies supplied fields, allowing group transfer while preserving identity.
func (s Single) Update(ctx context.Context, id int64, changes domain.Changes) (domain.Provider, error) {
	if err := validation.ID("id", id); err != nil {
		return domain.Provider{}, err
	}
	if err := validation.Changes(changes); err != nil {
		return domain.Provider{}, err
	}
	value, err := requireProvider(s.Repository.Patch(ctx, id, changes))
	return cache.AfterWrite(ctx, s.Configurations, value, err)
}

// Delete returns the removed provider or ErrNotFound; its group is unaffected.
func (s Single) Delete(ctx context.Context, id int64) (domain.Provider, error) {
	if err := validation.ID("id", id); err != nil {
		return domain.Provider{}, err
	}
	value, err := requireProvider(s.Repository.Delete(ctx, id))
	return cache.AfterWrite(ctx, s.Configurations, value, err)
}

func requireProvider(provider *domain.Provider, err error) (domain.Provider, error) {
	if err != nil {
		return domain.Provider{}, err
	}
	if provider == nil {
		return domain.Provider{}, domain.ErrNotFound
	}
	return *provider, nil
}
