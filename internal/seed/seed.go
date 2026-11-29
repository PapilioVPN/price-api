// Package seed coordinates the explicit, additive initial-data command.
package seed

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/PapilioVPN/price-api/internal/seed/postgres"
)

// Run inserts missing definitions in one transaction. It does not migrate the
// schema, fetch live quotes, change credentials, start schedules or write prices.
// Run before starting the API so its configuration caches/schedules load the data.
func Run(ctx context.Context, pool *pgxpool.Pool) ([]postgres.Change, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(context.WithoutCancel(ctx))
	changes, err := (postgres.Repository{DB: tx}).Apply(ctx)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return changes, nil
}
