package postgres

import (
	"context"
	_ "embed"
	"errors"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	"github.com/jackc/pgx/v5"
)

//go:embed queries/get_by_asset_id.sql
var getByAssetIDSQL string

//go:embed queries/symbols_by_asset_id.sql
var symbolsByAssetIDSQL string

// GetByAssetID uses independent scalar queries. One asset's child collection is
// an aggregate read, not an adaptation through the batch configuration path.
func (r Repository) GetByAssetID(ctx context.Context, id int64) (*domain.Configuration, error) {
	value, err := scanAsset(r.DB.QueryRow(ctx, getByAssetIDSQL, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := r.DB.Query(ctx, symbolsByAssetIDSQL, id)
	if err != nil {
		return nil, err
	}
	symbols, err := pgx.CollectRows(rows, scanSymbol)
	if err != nil {
		return nil, err
	}
	values := []domain.Configuration{value}
	attach(values, symbols)
	return &values[0], nil
}
