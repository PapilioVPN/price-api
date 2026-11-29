// Package services validates and executes catalog symbol operations.
// Single and Collection declare storage contracts beside their consumers.
package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	"github.com/PapilioVPN/price-api/internal/shared/cache"
)

// SingleRepository persists individual symbols in the caller's transaction.
// Missing reads, patches and deletes return nil; native error causes remain intact.
type SingleRepository interface {
	Create(context.Context, int64, string, domain.Profile) (domain.Symbol, error)
	GetByID(context.Context, int64) (*domain.Symbol, error)
	GetByCode(context.Context, string) (*domain.Symbol, error)
	Patch(context.Context, int64, domain.Changes) (*domain.Symbol, error)
	Delete(context.Context, int64) (*domain.Symbol, error)
}

// Single owns individual symbol definitions and required-record behavior.
type Single struct {
	Repository     SingleRepository
	Configurations cache.Forgetter
}

// Create defaults omitted activity to true and priority to zero.
// Storage enforces parent existence atomically, without a separate asset read.
func (s Single) Create(ctx context.Context, input domain.CreateInput) (domain.Symbol, error) {
	if err := validation.Create(input); err != nil {
		return domain.Symbol{}, err
	}
	active := true
	if input.IsActive.IsSpecified() {
		active = input.IsActive.GetOrEmpty()
	}
	value, err := s.Repository.Create(ctx, input.AssetID, input.Code, domain.Profile{
		Title: input.Title, Currency: input.Currency, IsActive: active,
		Description: input.Description, Color: input.Color, IconURL: input.IconURL,
		Priority: input.Priority.GetOrEmpty(),
	})
	return cache.AfterWrite(ctx, s.Configurations, value, err)
}

// GetByID includes inactive symbols and returns ErrNotFound when absent.
func (s Single) GetByID(ctx context.Context, id int64) (domain.Symbol, error) {
	if err := validation.ID("id", id); err != nil {
		return domain.Symbol{}, err
	}
	return requireSymbol(s.Repository.GetByID(ctx, id))
}

// GetByCode matches the exact case-sensitive code, including inactive symbols.
func (s Single) GetByCode(ctx context.Context, code string) (domain.Symbol, error) {
	if err := validation.Code("code", code); err != nil {
		return domain.Symbol{}, err
	}
	return requireSymbol(s.Repository.GetByCode(ctx, code))
}

// Update applies supplied fields without changing Code, AssetID or omitted values.
func (s Single) Update(ctx context.Context, id int64, changes domain.Changes) (domain.Symbol, error) {
	if err := validation.ID("id", id); err != nil {
		return domain.Symbol{}, err
	}
	if err := validation.Changes(changes); err != nil {
		return domain.Symbol{}, err
	}
	value, err := requireSymbol(s.Repository.Patch(ctx, id, changes))
	return cache.AfterWrite(ctx, s.Configurations, value, err)
}

// Delete returns the removed symbol or ErrNotFound, leaving its asset intact.
func (s Single) Delete(ctx context.Context, id int64) (domain.Symbol, error) {
	if err := validation.ID("id", id); err != nil {
		return domain.Symbol{}, err
	}
	value, err := requireSymbol(s.Repository.Delete(ctx, id))
	return cache.AfterWrite(ctx, s.Configurations, value, err)
}

func requireSymbol(symbol *domain.Symbol, err error) (domain.Symbol, error) {
	if err != nil {
		return domain.Symbol{}, err
	}
	if symbol == nil {
		return domain.Symbol{}, domain.ErrNotFound
	}
	return *symbol, nil
}
