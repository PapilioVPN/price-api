// Package migrations configures Goose against the process-owned PostgreSQL pool.
package migrations

import (
	"io/fs"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

// Open returns the native Goose provider for the supplied SQL migration filesystem.
// Close the provider after use; its pgx bridge leaves the caller's pool alive.
func Open(pool *pgxpool.Pool, files fs.FS, options ...goose.ProviderOption) (*goose.Provider, error) {
	db := stdlib.OpenDBFromPool(pool)
	options = append(options, goose.WithDisableGlobalRegistry(true))
	provider, err := goose.NewProvider(goose.DialectPostgres, db, files, options...)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return provider, nil
}
