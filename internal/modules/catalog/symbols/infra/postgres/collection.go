package postgres

import (
	"context"
	_ "embed"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
)

//go:embed queries/get_by_ids.sql
var getByIDsSQL string

//go:embed queries/get_by_codes.sql
var getByCodesSQL string

//go:embed queries/get_by_asset_id.sql
var getByAssetIDSQL string

//go:embed queries/get_by_asset_ids.sql
var getByAssetIDsSQL string

//go:embed queries/list.sql
var listSQL string

//go:embed queries/count.sql
var countSQL string

// GetByIDs reads a set in one query, omitting missing and duplicate IDs.
// Set results include inactive symbols and do not promise an order.
func (r Repository) GetByIDs(ctx context.Context, ids []int64) ([]domain.Symbol, error) {
	if len(ids) == 0 {
		return []domain.Symbol{}, nil
	}
	rows, err := r.DB.Query(ctx, getByIDsSQL, ids)
	if err != nil {
		return nil, err
	}
	return collectSymbols(rows)
}

// GetByCodes reads exact case-sensitive codes in one query, omitting misses and duplicates.
func (r Repository) GetByCodes(ctx context.Context, codes []string) ([]domain.Symbol, error) {
	if len(codes) == 0 {
		return []domain.Symbol{}, nil
	}
	rows, err := r.DB.Query(ctx, getByCodesSQL, codes)
	if err != nil {
		return nil, err
	}
	return collectSymbols(rows)
}

// GetByAssetID reads an asset's symbols, including inactive ones, in priority/ID order.
func (r Repository) GetByAssetID(ctx context.Context, assetID int64) ([]domain.Symbol, error) {
	rows, err := r.DB.Query(ctx, getByAssetIDSQL, assetID)
	if err != nil {
		return nil, err
	}
	return collectSymbols(rows)
}

// GetByAssetIDs reads symbols of several assets in one query, without duplicate rows.
// Each result retains its AssetID; missing assets contribute no rows. Order is unspecified.
func (r Repository) GetByAssetIDs(ctx context.Context, assetIDs []int64) ([]domain.Symbol, error) {
	if len(assetIDs) == 0 {
		return []domain.Symbol{}, nil
	}
	rows, err := r.DB.Query(ctx, getByAssetIDsSQL, assetIDs)
	if err != nil {
		return nil, err
	}
	return collectSymbols(rows)
}

// List reads the matching total and ordered page in two queries, regardless of page size.
func (r Repository) List(ctx context.Context, filter domain.Filter) (domain.Page, error) {
	var page domain.Page
	if err := r.DB.QueryRow(ctx, countSQL, filter.AssetID, filter.Query, filter.IsActive).Scan(&page.Total); err != nil {
		return domain.Page{}, err
	}
	rows, err := r.DB.Query(ctx, listSQL, filter.AssetID, filter.Query, filter.IsActive, filter.Limit, filter.Offset)
	if err != nil {
		return domain.Page{}, err
	}
	page.Items, err = collectSymbols(rows)
	if err != nil {
		return domain.Page{}, err
	}
	return page, nil
}
