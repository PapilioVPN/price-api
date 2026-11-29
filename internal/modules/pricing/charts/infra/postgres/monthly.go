package postgres

import (
	"context"
	_ "embed"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
)

//go:embed queries/monthly_asset.sql
var monthlyAssetSQL string

//go:embed queries/monthly_source.sql
var monthlySourceSQL string

// GetAssetMonthlyCandles combines retained monthly, hourly and base candles in
// one native query, including recent months that have not been compacted yet.
func (r Repository) GetAssetMonthlyCandles(ctx context.Context, id, baseInterval int64, input domain.Range) ([]domain.Candle, error) {
	rows, err := r.DB.Query(ctx, monthlyAssetSQL, id, baseInterval, input.From, input.To)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[domain.Candle])
}

func (r Repository) GetSourceMonthlyCandles(ctx context.Context, providerID, symbolID, baseInterval int64, input domain.Range) ([]domain.Candle, error) {
	rows, err := r.DB.Query(ctx, monthlySourceSQL, providerID, symbolID, baseInterval, input.From, input.To)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[domain.Candle])
}
