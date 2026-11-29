package postgres

import (
	"context"
	_ "embed"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

//go:embed queries/fetchers/get_by_fetcher_id.sql
var getByFetcherIDSQL string

//go:embed queries/extractors/get_by_fetcher_id.sql
var extractorsByFetcherIDSQL string

// GetByFetcherID reads one aggregate through scalar queries, independently of set
// reads. A missing or inactive fetcher/provider/group returns nil after one query;
// an eligible fetcher uses two queries regardless of the number of extractors.
func (r Repository) GetByFetcherID(ctx context.Context, fetcherID int64) (*domain.FetcherConfiguration, error) {
	configuration, err := scanFetcher(r.DB.QueryRow(ctx, getByFetcherIDSQL, fetcherID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := r.DB.Query(ctx, extractorsByFetcherIDSQL, fetcherID)
	if err != nil {
		return nil, err
	}
	configuration.Extractors, err = pgx.CollectRows(rows, scanExtractor)
	if err != nil {
		return nil, err
	}
	return &configuration, nil
}
