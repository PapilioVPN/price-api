package postgres

import (
	"context"
	_ "embed"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
)

//go:embed queries/get_by_symbol_ids.sql
var getBySymbolIDsSQL string

//go:embed queries/get_all.sql
var getAllSQL string

// GetBySymbolIDs uses one native set query, including inactive catalog records.
// Missing/duplicate IDs add no rows; an empty set performs no I/O.
func (r Repository) GetBySymbolIDs(ctx context.Context, symbolIDs []int64) ([]domain.Conversion, error) {
	if len(symbolIDs) == 0 {
		return []domain.Conversion{}, nil
	}
	rows, err := r.DB.Query(ctx, getBySymbolIDsSQL, symbolIDs)
	if err != nil {
		return nil, err
	}
	return collectConversions(rows)
}

// GetAll returns the complete symbol-ID-ordered snapshot without a page cutoff.
func (r Repository) GetAll(ctx context.Context) ([]domain.Conversion, error) {
	rows, err := r.DB.Query(ctx, getAllSQL)
	if err != nil {
		return nil, err
	}
	return collectConversions(rows)
}

func collectConversions(rows pgx.Rows) ([]domain.Conversion, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Conversion, error) {
		return scanConversion(row)
	})
}
