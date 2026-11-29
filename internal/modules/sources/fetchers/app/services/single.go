// Package services validates and manages fetcher configuration independently of execution.
// Single and Collection declare storage contracts beside their consumers.
package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/domain"
	"github.com/PapilioVPN/price-api/internal/shared/cache"
)

// SingleRepository persists individual definitions in the caller's transaction.
// Missing reads, patches and deletes return nil; native error causes remain intact.
type SingleRepository interface {
	Create(context.Context, int64, string, domain.Profile) (domain.Fetcher, error)
	GetByID(context.Context, int64) (*domain.Fetcher, error)
	GetByCode(context.Context, string) (*domain.Fetcher, error)
	Patch(context.Context, int64, domain.Changes) (*domain.Fetcher, error)
	Delete(context.Context, int64) (*domain.Fetcher, error)
}

// Single owns individual definitions and required-record behavior.
type Single struct {
	Repository     SingleRepository
	Configurations cache.Forgetter
}

// Create defaults omitted activity to true and requires an explicit positive interval.
// Storage checks provider existence without a separate lookup.
func (s Single) Create(ctx context.Context, input domain.CreateInput) (domain.Fetcher, error) {
	if err := validation.Create(input); err != nil {
		return domain.Fetcher{}, err
	}
	active := true
	if input.IsActive.IsSpecified() {
		active = input.IsActive.GetOrEmpty()
	}
	value, err := s.Repository.Create(ctx, input.ProviderID, input.Code, domain.Profile{
		Title: input.Title, IsActive: active, Request: input.Request, PollInterval: input.PollInterval,
	})
	return cache.AfterWrite(ctx, s.Configurations, value, err)
}

// GetByID includes inactive definitions and returns ErrNotFound when absent.
func (s Single) GetByID(ctx context.Context, id int64) (domain.Fetcher, error) {
	if err := validation.ID("id", id); err != nil {
		return domain.Fetcher{}, err
	}
	return requireFetcher(s.Repository.GetByID(ctx, id))
}

// GetByCode matches exact case-sensitive codes, including inactive definitions.
func (s Single) GetByCode(ctx context.Context, code string) (domain.Fetcher, error) {
	if err := validation.Code("code", code); err != nil {
		return domain.Fetcher{}, err
	}
	return requireFetcher(s.Repository.GetByCode(ctx, code))
}

// Update applies supplied fields while preserving Code and ProviderID.
func (s Single) Update(ctx context.Context, id int64, changes domain.Changes) (domain.Fetcher, error) {
	if err := validation.ID("id", id); err != nil {
		return domain.Fetcher{}, err
	}
	if err := validation.Changes(changes); err != nil {
		return domain.Fetcher{}, err
	}
	value, err := requireFetcher(s.Repository.Patch(ctx, id, changes))
	return cache.AfterWrite(ctx, s.Configurations, value, err)
}

// Delete returns the removed definition or ErrNotFound; its provider is unaffected.
func (s Single) Delete(ctx context.Context, id int64) (domain.Fetcher, error) {
	if err := validation.ID("id", id); err != nil {
		return domain.Fetcher{}, err
	}
	value, err := requireFetcher(s.Repository.Delete(ctx, id))
	return cache.AfterWrite(ctx, s.Configurations, value, err)
}

func requireFetcher(fetcher *domain.Fetcher, err error) (domain.Fetcher, error) {
	if err != nil {
		return domain.Fetcher{}, err
	}
	if fetcher == nil {
		return domain.Fetcher{}, domain.ErrNotFound
	}
	return *fetcher, nil
}
