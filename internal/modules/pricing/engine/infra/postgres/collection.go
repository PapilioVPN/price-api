package postgres

import (
	"context"
	_ "embed"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

//go:embed queries/fetchers/get_active.sql
var getActiveSQL string

//go:embed queries/fetchers/get_by_fetcher_ids.sql
var getByFetcherIDsSQL string

//go:embed queries/fetchers/get_by_provider_id.sql
var getByProviderIDSQL string

//go:embed queries/extractors/get_by_fetcher_ids.sql
var extractorsByFetcherIDsSQL string

// GetActive reads all fetchers with active providers/groups, without page limits.
// The complete configuration uses two queries, or one when no fetchers qualify.
func (r Repository) GetActive(ctx context.Context) ([]domain.FetcherConfiguration, error) {
	rows, err := r.DB.Query(ctx, getActiveSQL)
	if err != nil {
		return nil, err
	}
	return r.collect(ctx, rows)
}

// GetByFetcherIDs reads a native set, omitting missing/duplicate IDs. Empty input
// does no I/O. The same activity rules apply as in the single read.
func (r Repository) GetByFetcherIDs(ctx context.Context, fetcherIDs []int64) ([]domain.FetcherConfiguration, error) {
	if len(fetcherIDs) == 0 {
		return []domain.FetcherConfiguration{}, nil
	}
	rows, err := r.DB.Query(ctx, getByFetcherIDsSQL, fetcherIDs)
	if err != nil {
		return nil, err
	}
	return r.collect(ctx, rows)
}

// GetByProviderID reads all eligible fetchers of one provider.
// It is a native aggregate read for provider-scoped execution after login recovery.
func (r Repository) GetByProviderID(ctx context.Context, providerID int64) ([]domain.FetcherConfiguration, error) {
	rows, err := r.DB.Query(ctx, getByProviderIDSQL, providerID)
	if err != nil {
		return nil, err
	}
	return r.collect(ctx, rows)
}

// collect releases the parent rows before issuing the one native child-set query.
// Request and credential data are read once per fetcher, not once per extractor.
func (r Repository) collect(ctx context.Context, rows pgx.Rows) ([]domain.FetcherConfiguration, error) {
	configurations, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.FetcherConfiguration, error) {
		return scanFetcher(row)
	})
	if err != nil {
		return nil, err
	}
	if len(configurations) == 0 {
		return configurations, nil
	}
	ids := make([]int64, len(configurations))
	positions := make(map[int64]int, len(configurations))
	for i := range configurations {
		ids[i] = configurations[i].ID
		positions[ids[i]] = i
	}
	rows, err = r.DB.Query(ctx, extractorsByFetcherIDsSQL, ids)
	if err != nil {
		return nil, err
	}
	extractors, err := pgx.CollectRows(rows, scanExtractor)
	if err != nil {
		return nil, err
	}
	for _, extractor := range extractors {
		i := positions[extractor.FetcherID]
		configurations[i].Extractors = append(configurations[i].Extractors, extractor)
	}
	return configurations, nil
}
