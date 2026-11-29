// Package services owns pricing settings validation and configuration operations.
package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
)

// SingleRepository persists global settings using the caller's pool or transaction.
type SingleRepository interface {
	Get(context.Context) (*domain.Settings, error)
	Save(context.Context, domain.Settings) (domain.Settings, error)
}

// Single manages global engine settings without starting or changing a scheduler.
type Single struct{ Repository SingleRepository }

// Get requires an explicitly saved configuration, without inventing defaults.
func (s Single) Get(ctx context.Context) (domain.Settings, error) {
	settings, err := s.Repository.Get(ctx)
	if err != nil {
		return domain.Settings{}, err
	}
	if settings == nil {
		return domain.Settings{}, domain.ErrNotFound
	}
	return *settings, nil
}

// Save validates and replaces every mutable global setting in one storage call.
func (s Single) Save(ctx context.Context, input domain.Configuration) (domain.Settings, error) {
	if err := validation.Configuration(input); err != nil {
		return domain.Settings{}, err
	}
	return s.Repository.Save(ctx, domain.Settings{EngineEnabled: input.EngineEnabled,
		EngineInterval: input.EngineInterval, MaxConcurrentFetches: input.MaxConcurrentFetches})
}
