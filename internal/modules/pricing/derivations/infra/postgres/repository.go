// Package postgres persists asset derivation configuration using native pgx queries.
package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
)

// DB is implemented by pgxpool.Pool and pgx.Tx.
type DB interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Repository borrows a pool or caller-owned transaction; it never commits.
type Repository struct{ DB DB }

func scanDerivation(row pgx.Row) (domain.Derivation, error) {
	var value domain.Derivation
	err := row.Scan(&value.AssetCode, &value.SourceAssetCode, &value.Multiplier,
		&value.Divisor, &value.RoundingIncrement, &value.CreatedAt, &value.UpdatedAt)
	return value, err
}

func optionalDerivation(row pgx.Row) (*domain.Derivation, error) {
	value, err := scanDerivation(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &value, nil
}

func collectDerivations(rows pgx.Rows) ([]domain.Derivation, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Derivation, error) {
		return scanDerivation(row)
	})
}
