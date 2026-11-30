// Package services owns read-through caching of materialized engine configuration.
package services

import (
	"context"
	"log/slog"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

type SingleRepository interface {
	GetByFetcherID(context.Context, int64) (*domain.FetcherConfiguration, error)
}

type SingleCache interface {
	FindByFetcherID(context.Context, int64) (*domain.FetcherConfiguration, error)
	Store(context.Context, domain.FetcherConfiguration) error
}

// Single keeps an independent authoritative scalar path. Runtime composition
// supplies a pool-backed repository; transaction-scoped reads use PostgreSQL directly.
type Single struct {
	Repository SingleRepository
	Cache      SingleCache
}

func (q Single) GetByFetcherID(ctx context.Context, id int64) (*domain.FetcherConfiguration, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	value, err := q.Cache.FindByFetcherID(ctx, id)
	if err == nil && value != nil {
		return value, nil
	}
	cacheError(ctx, err)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	value, err = q.Repository.GetByFetcherID(ctx, id)
	if err != nil || value == nil {
		return value, err
	}
	cacheError(ctx, q.Cache.Store(ctx, *value))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return value, nil
}

// Execution can still read authoritative configuration if the optional cache
// fails. Cache diagnostics never include credentials, payloads or connection URLs.
func cacheError(ctx context.Context, err error) {
	if err != nil && ctx.Err() == nil {
		slog.WarnContext(ctx, "engine configuration cache unavailable")
	}
}
