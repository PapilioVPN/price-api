package postgres

import (
	"context"
	_ "embed"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
)

//go:embed queries/get_by_provider_ids.sql
var getByProviderIDsSQL string

// GetByProviderIDs reads a set in one query, including inactive definitions.
// Missing/duplicate IDs add no rows; empty input does no I/O. Order is unspecified.
func (r Repository) GetByProviderIDs(ctx context.Context, providerIDs []int64) ([]domain.Login, error) {
	if len(providerIDs) == 0 {
		return []domain.Login{}, nil
	}
	rows, err := r.DB.Query(ctx, getByProviderIDsSQL, providerIDs)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Login, error) { return scanLogin(row) })
}
