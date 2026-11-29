// Package postgres persists conversion configuration using native pgx queries.
package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
)

// DB is implemented by pgxpool.Pool and pgx.Tx.
type DB interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Repository borrows a pool or caller-owned transaction; it never commits.
type Repository struct{ DB DB }

func scanConversion(row pgx.Row) (domain.Conversion, error) {
	var value domain.Conversion
	err := row.Scan(&value.SymbolID, &value.SymbolCode, &value.AssetCode, &value.FromCurrency,
		&value.ToCurrency, &value.Multiplier, &value.Divisor, &value.ExchangeRateCode,
		&value.RoundingIncrement, &value.CreatedAt, &value.UpdatedAt)
	return value, err
}

func optionalConversion(row pgx.Row) (*domain.Conversion, error) {
	value, err := scanConversion(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &value, nil
}
