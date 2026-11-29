package bootstrap

import (
	"context"
	"log/slog"

	"github.com/PapilioVPN/price-api/internal/platform/postgres"
	"github.com/PapilioVPN/price-api/internal/seed"
	"github.com/PapilioVPN/price-api/internal/settings"
)

// Seed loads initial definitions without starting HTTP, Redis, workers or Fx.
func Seed(ctx context.Context, cfg settings.Config) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, cfg.Postgres.MigrationTimeout)
	defer cancel()
	pool, err := postgres.Open(ctx, cfg.Postgres.URL, cfg.Postgres.MaxConnections)
	if err != nil {
		return err
	}
	defer pool.Close()
	changes, err := seed.Run(ctx, pool)
	if err != nil {
		return err
	}
	for _, change := range changes {
		slog.InfoContext(ctx, "initial data seeded", "table", change.Table, "inserted", change.Inserted)
	}
	return nil
}
