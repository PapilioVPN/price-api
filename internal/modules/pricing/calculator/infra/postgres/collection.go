package postgres

import (
	"context"
	_ "embed"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	"github.com/jackc/pgx/v5"
)

//go:embed queries/get_by_asset_ids.sql
var getByAssetIDsSQL string

//go:embed queries/get_active.sql
var getActiveSQL string

//go:embed queries/symbols_by_asset_ids.sql
var symbolsByAssetIDsSQL string

func (r Repository) GetByAssetIDs(ctx context.Context, ids []int64) ([]domain.Configuration, error) {
	if len(ids) == 0 {
		return []domain.Configuration{}, nil
	}
	rows, err := r.DB.Query(ctx, getByAssetIDsSQL, ids)
	if err != nil {
		return nil, err
	}
	return r.collect(ctx, rows)
}

// GetActive selects enabled asset schedules; manual reads remain independent.
func (r Repository) GetActive(ctx context.Context) ([]domain.Configuration, error) {
	rows, err := r.DB.Query(ctx, getActiveSQL)
	if err != nil {
		return nil, err
	}
	return r.collect(ctx, rows)
}

func (r Repository) collect(ctx context.Context, rows pgx.Rows) ([]domain.Configuration, error) {
	values, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Configuration, error) { return scanAsset(row) })
	if err != nil {
		return nil, err
	}
	if len(values) == 0 {
		return values, nil
	}
	ids := make([]int64, len(values))
	for i, value := range values {
		ids[i] = value.AssetID
	}
	rows, err = r.DB.Query(ctx, symbolsByAssetIDsSQL, ids)
	if err != nil {
		return nil, err
	}
	symbols, err := pgx.CollectRows(rows, scanSymbol)
	if err != nil {
		return nil, err
	}
	attach(values, symbols)
	return values, nil
}
