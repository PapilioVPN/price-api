// Package services validates and executes independent catalog bubble operations.
// Single and Collection declare their own storage contracts beside their consumers.
package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/domain"
)

// SingleRepository persists individual definitions and joins the caller's transaction.
// Missing reads, patches and deletes return nil; storage error causes remain inspectable.
type SingleRepository interface {
	Create(context.Context, string, domain.Profile) (domain.Bubble, error)
	GetByID(context.Context, int64) (*domain.Bubble, error)
	GetByCode(context.Context, string) (*domain.Bubble, error)
	Patch(context.Context, int64, domain.Changes) (*domain.Bubble, error)
	Delete(context.Context, int64) (*domain.Bubble, error)
}

// Single owns individual bubble definitions without consulting asset storage.
type Single struct{ Repository SingleRepository }

// Create preserves the supplied code and defaults omitted activity to true and priority to zero.
func (s Single) Create(ctx context.Context, input domain.CreateInput) (domain.Bubble, error) {
	if err := validation.Create(input); err != nil {
		return domain.Bubble{}, err
	}
	active := true
	if input.IsActive.IsSpecified() {
		active = input.IsActive.GetOrEmpty()
	}
	return s.Repository.Create(ctx, input.Code, domain.Profile{
		Title: input.Title, IsActive: active, Color: input.Color,
		IconURL: input.IconURL, Priority: input.Priority.GetOrEmpty(),
	})
}

// GetByID includes inactive definitions and identifies missing records with ErrNotFound.
func (s Single) GetByID(ctx context.Context, id int64) (domain.Bubble, error) {
	if err := validation.ID("id", id); err != nil {
		return domain.Bubble{}, err
	}
	return requireBubble(s.Repository.GetByID(ctx, id))
}

// GetByCode matches the exact case-sensitive code, including inactive definitions.
func (s Single) GetByCode(ctx context.Context, code string) (domain.Bubble, error) {
	if err := validation.Code("code", code); err != nil {
		return domain.Bubble{}, err
	}
	return requireBubble(s.Repository.GetByCode(ctx, code))
}

// Update applies supplied fields directly, preserving omitted fields and identity.
func (s Single) Update(ctx context.Context, id int64, changes domain.Changes) (domain.Bubble, error) {
	if err := validation.ID("id", id); err != nil {
		return domain.Bubble{}, err
	}
	if err := validation.Changes(changes); err != nil {
		return domain.Bubble{}, err
	}
	return requireBubble(s.Repository.Patch(ctx, id, changes))
}

// Delete returns the removed bubble definition or ErrNotFound; assets are unaffected.
func (s Single) Delete(ctx context.Context, id int64) (domain.Bubble, error) {
	if err := validation.ID("id", id); err != nil {
		return domain.Bubble{}, err
	}
	return requireBubble(s.Repository.Delete(ctx, id))
}

func requireBubble(bubble *domain.Bubble, err error) (domain.Bubble, error) {
	if err != nil {
		return domain.Bubble{}, err
	}
	if bubble == nil {
		return domain.Bubble{}, domain.ErrNotFound
	}
	return *bubble, nil
}
