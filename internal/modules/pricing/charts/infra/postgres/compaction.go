package postgres

import (
	"context"
	_ "embed"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
)

//go:embed queries/compact_assets.sql
var compactAssetsSQL string

//go:embed queries/compact_sources.sql
var compactSourcesSQL string

// CompactAssets uses one bounded statement: replacement failure rolls back the
// deleted rows too. It also merges late data with an existing coarser candle.
func (r Repository) CompactAssets(ctx context.Context, input domain.Compaction) (domain.CompactionResult, error) {
	rows, err := r.DB.Query(ctx, compactAssetsSQL, input.SourceSeconds, input.Before, input.TargetSeconds, input.Limit)
	if err != nil {
		return domain.CompactionResult{}, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[domain.CompactionResult])
}

func (r Repository) CompactSources(ctx context.Context, input domain.Compaction) (domain.CompactionResult, error) {
	rows, err := r.DB.Query(ctx, compactSourcesSQL, input.SourceSeconds, input.Before, input.TargetSeconds, input.Limit)
	if err != nil {
		return domain.CompactionResult{}, err
	}
	return pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[domain.CompactionResult])
}
