// Package postgres persists bubble reference settings using native pgx queries.
package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
)

// DB is implemented by pgxpool.Pool and pgx.Tx.
type DB interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Repository borrows a pool or caller-owned transaction; it never commits.
type Repository struct{ DB DB }

func scanSettings(row pgx.Row) (domain.Settings, error) {
	var value domain.Settings
	err := row.Scan(&value.BubbleCode, &value.SymbolCodes, &value.Aggregation,
		&value.GroupPriorities, &value.CreatedAt, &value.UpdatedAt)
	return value, err
}

func optionalSettings(row pgx.Row) (*domain.Settings, error) {
	value, err := scanSettings(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &value, nil
}
