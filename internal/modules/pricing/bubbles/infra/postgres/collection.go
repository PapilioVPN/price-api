package postgres

import (
	"context"
	_ "embed"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
)

//go:embed queries/get_by_codes.sql
var getByCodesSQL string

//go:embed queries/get_all.sql
var getAllSQL string

// GetByCodes uses one native set query. Missing and duplicate codes add no rows;
// empty input performs no I/O. Order is unspecified.
func (r Repository) GetByCodes(ctx context.Context, codes []string) ([]domain.Settings, error) {
	if len(codes) == 0 {
		return []domain.Settings{}, nil
	}
	rows, err := r.DB.Query(ctx, getByCodesSQL, codes)
	if err != nil {
		return nil, err
	}
	return collectSettings(rows)
}

// GetAll returns the complete code-ordered snapshot without a page cutoff.
// Catalog activity and runtime eligibility belong to the consuming operation.
func (r Repository) GetAll(ctx context.Context) ([]domain.Settings, error) {
	rows, err := r.DB.Query(ctx, getAllSQL)
	if err != nil {
		return nil, err
	}
	return collectSettings(rows)
}

func collectSettings(rows pgx.Rows) ([]domain.Settings, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Settings, error) {
		return scanSettings(row)
	})
}
