package services

import (
	"context"
	"sort"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
)

type CollectionRepository interface {
	GetActive(context.Context) ([]domain.Configuration, error)
	GetByAssetIDs(context.Context, []int64) ([]domain.Configuration, error)
}

type CollectionCache interface {
	GetByAssetIDs(context.Context, []int64) ([]domain.Configuration, error)
	FindSelection(context.Context, string) ([]domain.Configuration, bool, error)
	StoreMany(context.Context, []domain.Configuration) error
	StoreSelection(context.Context, string, []domain.Configuration) error
}

type Collection struct {
	Repository CollectionRepository
	Cache      CollectionCache
}

func (q Collection) GetByAssetIDs(ctx context.Context, ids []int64) ([]domain.Configuration, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	unique := make([]int64, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if !seen[id] {
			unique = append(unique, id)
			seen[id] = true
		}
	}
	if len(unique) == 0 {
		return []domain.Configuration{}, nil
	}
	hits, err := q.Cache.GetByAssetIDs(ctx, unique)
	if err != nil {
		cacheError(ctx, err)
		hits = nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	found := make(map[int64]domain.Configuration, len(unique))
	for _, value := range hits {
		found[value.AssetID] = value
	}
	missing := make([]int64, 0, len(unique))
	for _, id := range unique {
		if _, hit := found[id]; !hit {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		values, err := q.Repository.GetByAssetIDs(ctx, missing)
		if err != nil {
			return nil, err
		}
		cacheError(ctx, q.Cache.StoreMany(ctx, values))
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, value := range values {
			found[value.AssetID] = value
		}
	}
	values := make([]domain.Configuration, 0, len(found))
	for _, value := range found {
		values = append(values, value)
	}
	sort.Slice(values, func(i, j int) bool { return values[i].AssetID < values[j].AssetID })
	return values, nil
}

// GetActive caches the complete eligible snapshot, including an empty selection.
// It never reconstructs that selection from previously cached individual records.
func (q Collection) GetActive(ctx context.Context) ([]domain.Configuration, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	values, hit, err := q.Cache.FindSelection(ctx, "active")
	if err == nil && hit {
		return values, nil
	}
	cacheError(ctx, err)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	values, err = q.Repository.GetActive(ctx)
	if err != nil {
		return nil, err
	}
	cacheError(ctx, q.Cache.StoreSelection(ctx, "active", values))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return values, nil
}
