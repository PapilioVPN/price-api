package services

import (
	"context"
	"sort"
	"strconv"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

type CollectionRepository interface {
	GetActive(context.Context) ([]domain.FetcherConfiguration, error)
	GetByFetcherIDs(context.Context, []int64) ([]domain.FetcherConfiguration, error)
	GetByProviderID(context.Context, int64) ([]domain.FetcherConfiguration, error)
}

type CollectionCache interface {
	GetByFetcherIDs(context.Context, []int64) ([]domain.FetcherConfiguration, error)
	FindSelection(context.Context, string) ([]domain.FetcherConfiguration, bool, error)
	StoreMany(context.Context, []domain.FetcherConfiguration) error
	StoreSelection(context.Context, string, []domain.FetcherConfiguration) error
}

type Collection struct {
	Repository CollectionRepository
	Cache      CollectionCache
}

func (q Collection) GetByFetcherIDs(ctx context.Context, ids []int64) ([]domain.FetcherConfiguration, error) {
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
		return []domain.FetcherConfiguration{}, nil
	}
	hits, err := q.Cache.GetByFetcherIDs(ctx, unique)
	if err != nil {
		cacheError(ctx, err)
		hits = nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	found := make(map[int64]domain.FetcherConfiguration, len(unique))
	for _, value := range hits {
		found[value.ID] = value
	}
	missing := make([]int64, 0, len(unique))
	for _, id := range unique {
		if _, hit := found[id]; !hit {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		values, err := q.Repository.GetByFetcherIDs(ctx, missing)
		if err != nil {
			return nil, err
		}
		cacheError(ctx, q.Cache.StoreMany(ctx, values))
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, value := range values {
			found[value.ID] = value
		}
	}
	values := make([]domain.FetcherConfiguration, 0, len(found))
	for _, value := range found {
		values = append(values, value)
	}
	sort.Slice(values, func(i, j int) bool { return values[i].ID < values[j].ID })
	return values, nil
}

// GetActive caches the complete eligible snapshot, including an empty selection.
// It never reconstructs that selection from previously cached individual records.
func (q Collection) GetActive(ctx context.Context) ([]domain.FetcherConfiguration, error) {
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

func (q Collection) GetByProviderID(ctx context.Context, id int64) ([]domain.FetcherConfiguration, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	field := "provider:" + strconv.FormatInt(id, 10)
	values, hit, err := q.Cache.FindSelection(ctx, field)
	if err == nil && hit {
		return values, nil
	}
	cacheError(ctx, err)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	values, err = q.Repository.GetByProviderID(ctx, id)
	if err != nil {
		return nil, err
	}
	cacheError(ctx, q.Cache.StoreSelection(ctx, field, values))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return values, nil
}
