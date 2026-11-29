package postgres

import (
	"context"
	_ "embed"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/domain"
)

//go:embed queries/catalog_all.sql
var catalogAllSQL string

//go:embed queries/catalog_codes.sql
var catalogCodesSQL string

//go:embed queries/catalog_exists.sql
var catalogExistsSQL string

// GetAll reads the complete display projection with independent optional filters.
func (r Repository) GetAll(ctx context.Context, active, hidden *bool) ([]domain.CatalogEntry, error) {
	rows, err := r.DB.Query(ctx, catalogAllSQL, active, hidden)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[domain.CatalogEntry])
}

func (r Repository) GetCatalogCodes(ctx context.Context, active, hidden *bool) ([]string, error) {
	rows, err := r.DB.Query(ctx, catalogCodesSQL, active, hidden)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (r Repository) CatalogExists(ctx context.Context, code string, active, hidden *bool) (bool, error) {
	var exists bool
	err := r.DB.QueryRow(ctx, catalogExistsSQL, code, active, hidden).Scan(&exists)
	return exists, err
}
