package bootstrap

import (
	"context"
	"errors"
	"log/slog"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"github.com/PapilioVPN/price-api/internal/platform/migrations"
	"github.com/PapilioVPN/price-api/internal/platform/postgres"
	"github.com/PapilioVPN/price-api/internal/settings"
	migrationfiles "github.com/PapilioVPN/price-api/migrations/postgres"
)

// Migrate runs pending embedded SQL migrations without starting HTTP, Redis or jobs.
// Goose owns version tracking and each migration's transaction.
func Migrate(ctx context.Context, cfg settings.Config) error {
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
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return err
	}
	provider, err := migrations.Open(pool, migrationfiles.Files, goose.WithSessionLocker(locker))
	if err != nil {
		return err
	}
	applied, err := provider.Up(ctx)
	err = errors.Join(err, provider.Close())
	if err != nil {
		return err
	}
	slog.InfoContext(ctx, "postgres migrations completed", "applied", len(applied))
	return nil
}
