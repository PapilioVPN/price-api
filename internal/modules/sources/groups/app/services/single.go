// Package services validates and executes independent source group operations.
// Single and Collection declare their own storage contracts beside their consumers.
package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/sources/groups/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/sources/groups/domain"
	"github.com/PapilioVPN/price-api/internal/shared/cache"
)

// SingleRepository persists individual definitions and joins the caller's transaction.
// Missing reads, patches and deletes return nil; storage error causes remain inspectable.
type SingleRepository interface {
	Create(context.Context, string, domain.Profile) (domain.Group, error)
	GetByID(context.Context, int64) (*domain.Group, error)
	GetByCode(context.Context, string) (*domain.Group, error)
	Patch(context.Context, int64, domain.Changes) (*domain.Group, error)
	Delete(context.Context, int64) (*domain.Group, error)
}

// ProviderLookup reads authoritative usage without loading provider records.
type ProviderLookup interface {
	ExistsByGroupID(context.Context, int64) (bool, error)
}

// Single owns individual group definitions and their activity settings.
type Single struct {
	Configurations cache.Forgetter
	Repository     SingleRepository
	Providers      ProviderLookup
}

// Create preserves the supplied code and defaults omitted activity to true.
func (s Single) Create(ctx context.Context, input domain.CreateInput) (domain.Group, error) {
	if err := validation.Create(input); err != nil {
		return domain.Group{}, err
	}
	active := true
	if input.IsActive.IsSpecified() {
		active = input.IsActive.GetOrEmpty()
	}
	value, err := s.Repository.Create(ctx, input.Code, domain.Profile{
		Title: input.Title, IsActive: active,
	})
	return cache.AfterWrite(ctx, s.Configurations, value, err)
}

// GetByID includes inactive definitions and identifies missing records with ErrNotFound.
func (s Single) GetByID(ctx context.Context, id int64) (domain.Group, error) {
	if err := validation.ID("id", id); err != nil {
		return domain.Group{}, err
	}
	return requireGroup(s.Repository.GetByID(ctx, id))
}

// GetByCode matches the exact case-sensitive code, including inactive definitions.
func (s Single) GetByCode(ctx context.Context, code string) (domain.Group, error) {
	if err := validation.Code("code", code); err != nil {
		return domain.Group{}, err
	}
	return requireGroup(s.Repository.GetByCode(ctx, code))
}

// Update applies supplied fields directly, preserving omitted fields and identity.
func (s Single) Update(ctx context.Context, id int64, changes domain.Changes) (domain.Group, error) {
	if err := validation.ID("id", id); err != nil {
		return domain.Group{}, err
	}
	if err := validation.Changes(changes); err != nil {
		return domain.Group{}, err
	}
	value, err := requireGroup(s.Repository.Patch(ctx, id, changes))
	return cache.AfterWrite(ctx, s.Configurations, value, err)
}

// Delete rejects a group referenced by any provider, including inactive ones.
func (s Single) Delete(ctx context.Context, id int64) (domain.Group, error) {
	if err := validation.ID("id", id); err != nil {
		return domain.Group{}, err
	}
	used, err := s.Providers.ExistsByGroupID(ctx, id)
	if err != nil {
		return domain.Group{}, err
	}
	if used {
		return domain.Group{}, domain.ErrInUse
	}
	value, err := requireGroup(s.Repository.Delete(ctx, id))
	return cache.AfterWrite(ctx, s.Configurations, value, err)
}

func requireGroup(group *domain.Group, err error) (domain.Group, error) {
	if err != nil {
		return domain.Group{}, err
	}
	if group == nil {
		return domain.Group{}, domain.ErrNotFound
	}
	return *group, nil
}
