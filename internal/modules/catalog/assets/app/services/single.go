// Package services validates and executes catalog asset operations.
// Single owns individual-record operations; Collection owns set reads and pages.
// Each service declares its storage contract beside the operations that consume it.
package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/domain"
	"github.com/PapilioVPN/price-api/internal/shared/cache"
)

// SingleRepository persists single assets. Absent reads, updates and deletes return nil.
// Implementations preserve storage errors and join the caller's transaction.
type SingleRepository interface {
	Create(context.Context, string, domain.Profile) (domain.Asset, error)
	GetByID(context.Context, int64) (*domain.Asset, error)
	GetByCode(context.Context, string) (*domain.Asset, error)
	Patch(context.Context, int64, domain.Changes) (*domain.Asset, error)
	Delete(context.Context, int64) (*domain.Asset, error)
}

// Single owns validation and required-record behavior for individual catalog assets.
type Single struct {
	Repository     SingleRepository
	Configurations cache.Forgetter
}

// Create preserves the code as supplied and defaults omitted activity to true and priority to zero.
func (s Single) Create(ctx context.Context, input domain.CreateInput) (domain.Asset, error) {
	if err := validation.Create(input); err != nil {
		return domain.Asset{}, err
	}
	active := true
	if input.IsActive.IsSpecified() {
		active = input.IsActive.GetOrEmpty()
	}
	value, err := s.Repository.Create(ctx, input.Code, domain.Profile{
		Title: input.Title, IsActive: active, Color: input.Color,
		IsHidden: input.IsHidden.GetOrEmpty(),
		IconURL:  input.IconURL, Priority: input.Priority.GetOrEmpty(),
	})
	return cache.AfterWrite(ctx, s.Configurations, value, err)
}

// GetByID includes inactive assets and returns domain.ErrNotFound for an absent record.
func (s Single) GetByID(ctx context.Context, id int64) (domain.Asset, error) {
	if err := validation.ID("id", id); err != nil {
		return domain.Asset{}, err
	}
	return requireAsset(s.Repository.GetByID(ctx, id))
}

// GetByCode matches the exact case-sensitive code, including inactive assets.
func (s Single) GetByCode(ctx context.Context, code string) (domain.Asset, error) {
	if err := validation.Code("code", code); err != nil {
		return domain.Asset{}, err
	}
	return requireAsset(s.Repository.GetByCode(ctx, code))
}

// Update applies supplied fields, preserving omitted values and the immutable code.
// Explicit null clears Color and IconURL; an empty change set is invalid.
func (s Single) Update(ctx context.Context, id int64, changes domain.Changes) (domain.Asset, error) {
	if err := validation.ID("id", id); err != nil {
		return domain.Asset{}, err
	}
	if err := validation.Changes(changes); err != nil {
		return domain.Asset{}, err
	}
	value, err := requireAsset(s.Repository.Patch(ctx, id, changes))
	return cache.AfterWrite(ctx, s.Configurations, value, err)
}

// Delete returns the removed asset or domain.ErrNotFound when it is absent.
func (s Single) Delete(ctx context.Context, id int64) (domain.Asset, error) {
	if err := validation.ID("id", id); err != nil {
		return domain.Asset{}, err
	}
	value, err := requireAsset(s.Repository.Delete(ctx, id))
	return cache.AfterWrite(ctx, s.Configurations, value, err)
}

func requireAsset(asset *domain.Asset, err error) (domain.Asset, error) {
	if err != nil {
		return domain.Asset{}, err
	}
	if asset == nil {
		return domain.Asset{}, domain.ErrNotFound
	}
	return *asset, nil
}
