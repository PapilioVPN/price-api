// Package postgres inserts the initial pricing dataset with native set queries.
package postgres

import (
	"context"
	"embed"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

//go:embed queries/*.sql
var queries embed.FS

type DB interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

type Repository struct{ DB DB }

// Change counts new records only. Existing records and user edits are preserved.
type Change struct {
	Table    string
	Inserted int64
}

// Apply borrows the caller's transaction. Statements are ordered by their real
// dependencies and insert sets, never one query per seeded record.
func (r Repository) Apply(ctx context.Context) ([]Change, error) {
	tables := []string{"assets", "bubbles", "symbols", "groups", "providers", "fetchers", "extractors",
		"settings", "asset_settings", "conversions", "derivations", "bubble_settings", "logins"}
	changes := make([]Change, 0, len(tables))
	for _, table := range tables {
		sql, err := queries.ReadFile("queries/" + table + ".sql")
		if err != nil {
			return nil, fmt.Errorf("read seed %s: %w", table, err)
		}
		tag, err := r.DB.Exec(ctx, string(sql))
		if err != nil {
			return nil, fmt.Errorf("seed %s: %w", table, err)
		}
		changes = append(changes, Change{Table: table, Inserted: tag.RowsAffected()})
	}
	return changes, nil
}
