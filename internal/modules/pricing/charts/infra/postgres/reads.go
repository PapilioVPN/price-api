package postgres

import (
	"context"
	_ "embed"

	"github.com/jackc/pgx/v5"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
)

//go:embed queries/chart_asset.sql
var chartAssetSQL string

//go:embed queries/chart_source.sql
var chartSourceSQL string

//go:embed queries/previous_asset.sql
var previousAssetSQL string

//go:embed queries/previous_source.sql
var previousSourceSQL string

//go:embed queries/asset_code.sql
var assetCodeSQL string

//go:embed queries/asset_id_by_code.sql
var assetIDByCodeSQL string

//go:embed queries/source_currency.sql
var sourceCurrencySQL string

// GetAssetChartCandles returns only the requested resolution, not base candles.
// Native aggregation preserves integer prices and leaves absent buckets absent.
func (r Repository) GetAssetChartCandles(ctx context.Context, id, baseInterval int64, input domain.Range) ([]domain.Candle, error) {
	rows, err := r.DB.Query(ctx, chartAssetSQL, id, baseInterval, input.From, input.To, input.IntervalSeconds)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[domain.Candle])
}

func (r Repository) GetSourceChartCandles(ctx context.Context, providerID, symbolID, baseInterval int64, input domain.Range) ([]domain.Candle, error) {
	rows, err := r.DB.Query(ctx, chartSourceSQL, providerID, symbolID, baseInterval, input.From, input.To, input.IntervalSeconds)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[domain.Candle])
}

func (r Repository) GetAssetPreviousClose(ctx context.Context, id, interval, before int64) (*int64, error) {
	rows, err := r.DB.Query(ctx, previousAssetSQL, id, interval, before)
	if err != nil {
		return nil, err
	}
	values, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil || len(values) == 0 {
		return nil, err
	}
	return &values[0], nil
}
func (r Repository) GetSourcePreviousClose(ctx context.Context, providerID, symbolID, interval, before int64) (*int64, error) {
	rows, err := r.DB.Query(ctx, previousSourceSQL, providerID, symbolID, interval, before)
	if err != nil {
		return nil, err
	}
	values, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil || len(values) == 0 {
		return nil, err
	}
	return &values[0], nil
}
func (r Repository) GetAssetCode(ctx context.Context, id int64) (*string, error) {
	rows, err := r.DB.Query(ctx, assetCodeSQL, id)
	if err != nil {
		return nil, err
	}
	values, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(values) == 0 {
		return nil, err
	}
	return &values[0], nil
}

func (r Repository) GetAssetIDByCode(ctx context.Context, code string, active, hidden *bool) (*int64, error) {
	rows, err := r.DB.Query(ctx, assetIDByCodeSQL, code, active, hidden)
	if err != nil {
		return nil, err
	}
	values, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil || len(values) == 0 {
		return nil, err
	}
	return &values[0], nil
}
func (r Repository) GetSourceCurrency(ctx context.Context, providerID, symbolID int64) (*symboldomain.Currency, error) {
	rows, err := r.DB.Query(ctx, sourceCurrencySQL, providerID, symbolID)
	if err != nil {
		return nil, err
	}
	values, err := pgx.CollectRows(rows, pgx.RowTo[symboldomain.Currency])
	if err != nil || len(values) == 0 {
		return nil, err
	}
	return &values[0], nil
}
