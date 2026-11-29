// Package postgres stores materialized integer candles using native pgx and SQL.
package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type DB interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// Repository borrows a pool or caller-owned transaction; it never commits it.
type Repository struct{ DB DB }
