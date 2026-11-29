// Package services validates and manages extractor configuration independently of execution.
// Single and Collection declare storage contracts beside their consumers.
package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/sources/extractors/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
	"github.com/PapilioVPN/price-api/internal/shared/cache"
)

// SingleRepository persists individual definitions in the caller's transaction.
// Missing reads, patches and deletes return nil; native error causes remain intact.
type SingleRepository interface {
	Create(context.Context, int64, int64, string, domain.Profile) (domain.Extractor, error)
	GetByID(context.Context, int64) (*domain.Extractor, error)
	GetByCode(context.Context, string) (*domain.Extractor, error)
	Patch(context.Context, int64, domain.Changes) (*domain.Extractor, error)
	Delete(context.Context, int64) (*domain.Extractor, error)
}

// Single owns individual definitions and required-record behavior.
type Single struct {
	Repository     SingleRepository
	Configurations cache.Forgetter
}

// Create defaults omitted activity to true and requires an explicit extraction configuration.
// Storage checks parent existence without a separate lookup.
func (s Single) Create(ctx context.Context, input domain.CreateInput) (domain.Extractor, error) {
	if err := validation.Create(input); err != nil {
		return domain.Extractor{}, err
	}
	active := true
	if input.IsActive.IsSpecified() {
		active = input.IsActive.GetOrEmpty()
	}
	value, err := s.Repository.Create(ctx, input.FetcherID, input.SymbolID, input.Code, domain.Profile{
		Title: input.Title, IsActive: active, Format: input.Format, Fields: input.Fields,
	})
	return cache.AfterWrite(ctx, s.Configurations, value, err)
}

// GetByID includes inactive definitions and returns ErrNotFound when absent.
func (s Single) GetByID(ctx context.Context, id int64) (domain.Extractor, error) {
	if err := validation.ID("id", id); err != nil {
		return domain.Extractor{}, err
	}
	return requireExtractor(s.Repository.GetByID(ctx, id))
}

// GetByCode matches exact case-sensitive codes, including inactive definitions.
func (s Single) GetByCode(ctx context.Context, code string) (domain.Extractor, error) {
	if err := validation.Code("code", code); err != nil {
		return domain.Extractor{}, err
	}
	return requireExtractor(s.Repository.GetByCode(ctx, code))
}

// Update applies supplied fields while preserving Code, FetcherID and SymbolID.
func (s Single) Update(ctx context.Context, id int64, changes domain.Changes) (domain.Extractor, error) {
	if err := validation.ID("id", id); err != nil {
		return domain.Extractor{}, err
	}
	if err := validation.Changes(changes); err != nil {
		return domain.Extractor{}, err
	}
	value, err := requireExtractor(s.Repository.Patch(ctx, id, changes))
	return cache.AfterWrite(ctx, s.Configurations, value, err)
}

// Delete returns the removed definition or ErrNotFound; its fetcher and symbol are unaffected.
func (s Single) Delete(ctx context.Context, id int64) (domain.Extractor, error) {
	if err := validation.ID("id", id); err != nil {
		return domain.Extractor{}, err
	}
	value, err := requireExtractor(s.Repository.Delete(ctx, id))
	return cache.AfterWrite(ctx, s.Configurations, value, err)
}

func requireExtractor(extractor *domain.Extractor, err error) (domain.Extractor, error) {
	if err != nil {
		return domain.Extractor{}, err
	}
	if extractor == nil {
		return domain.Extractor{}, domain.ErrNotFound
	}
	return *extractor, nil
}
