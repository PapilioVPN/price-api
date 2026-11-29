package postgres

import (
	"context"
	_ "embed"

	"github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
)

//go:embed queries/get_by_ids.sql
var getByIDsSQL string

//go:embed queries/get_by_codes.sql
var getByCodesSQL string

//go:embed queries/get_by_fetcher_id.sql
var getByFetcherIDSQL string

//go:embed queries/get_by_fetcher_ids.sql
var getByFetcherIDsSQL string

//go:embed queries/get_by_symbol_id.sql
var getBySymbolIDSQL string

//go:embed queries/get_by_symbol_ids.sql
var getBySymbolIDsSQL string

//go:embed queries/list.sql
var listSQL string

//go:embed queries/count.sql
var countSQL string

// GetByIDs reads one set query, omitting missing and duplicate IDs.
// Results include inactive definitions and do not promise an order.
func (r Repository) GetByIDs(ctx context.Context, ids []int64) ([]domain.Extractor, error) {
	if len(ids) == 0 {
		return []domain.Extractor{}, nil
	}
	rows, err := r.DB.Query(ctx, getByIDsSQL, ids)
	if err != nil {
		return nil, err
	}
	return collectExtractors(rows)
}

// GetByCodes reads exact codes in one query, omitting missing and duplicate codes.
func (r Repository) GetByCodes(ctx context.Context, codes []string) ([]domain.Extractor, error) {
	if len(codes) == 0 {
		return []domain.Extractor{}, nil
	}
	rows, err := r.DB.Query(ctx, getByCodesSQL, codes)
	if err != nil {
		return nil, err
	}
	return collectExtractors(rows)
}

// GetByFetcherID reads one fetcher's definitions, including inactive ones, in ID order.
func (r Repository) GetByFetcherID(ctx context.Context, fetcherID int64) ([]domain.Extractor, error) {
	rows, err := r.DB.Query(ctx, getByFetcherIDSQL, fetcherID)
	if err != nil {
		return nil, err
	}
	return collectExtractors(rows)
}

// GetByFetcherIDs reads several fetchers' definitions in one query.
// Each result retains FetcherID; missing/duplicate inputs add no rows. Order is unspecified.
func (r Repository) GetByFetcherIDs(ctx context.Context, fetcherIDs []int64) ([]domain.Extractor, error) {
	if len(fetcherIDs) == 0 {
		return []domain.Extractor{}, nil
	}
	rows, err := r.DB.Query(ctx, getByFetcherIDsSQL, fetcherIDs)
	if err != nil {
		return nil, err
	}
	return collectExtractors(rows)
}

// GetBySymbolID reads one symbol's definitions, including inactive ones, in ID order.
func (r Repository) GetBySymbolID(ctx context.Context, symbolID int64) ([]domain.Extractor, error) {
	rows, err := r.DB.Query(ctx, getBySymbolIDSQL, symbolID)
	if err != nil {
		return nil, err
	}
	return collectExtractors(rows)
}

// GetBySymbolIDs reads several symbols' definitions in one query.
// Each result retains SymbolID; missing/duplicate inputs add no rows. Order is unspecified.
func (r Repository) GetBySymbolIDs(ctx context.Context, symbolIDs []int64) ([]domain.Extractor, error) {
	if len(symbolIDs) == 0 {
		return []domain.Extractor{}, nil
	}
	rows, err := r.DB.Query(ctx, getBySymbolIDsSQL, symbolIDs)
	if err != nil {
		return nil, err
	}
	return collectExtractors(rows)
}

// List reads the matching total and ID-ordered page in two queries.
func (r Repository) List(ctx context.Context, filter domain.Filter) (domain.Page, error) {
	var page domain.Page
	if err := r.DB.QueryRow(ctx, countSQL, filter.FetcherID, filter.SymbolID, filter.Query, filter.IsActive).Scan(&page.Total); err != nil {
		return domain.Page{}, err
	}
	rows, err := r.DB.Query(ctx, listSQL, filter.FetcherID, filter.SymbolID, filter.Query, filter.IsActive, filter.Limit, filter.Offset)
	if err != nil {
		return domain.Page{}, err
	}
	page.Items, err = collectExtractors(rows)
	if err != nil {
		return domain.Page{}, err
	}
	return page, nil
}
