// Package postgres owns native PostgreSQL reads and writes for quote providers.
package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
)

// DB is the query protocol implemented by pgxpool.Pool and pgx.Tx.
type DB interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Repository borrows the caller's pool or transaction and never commits it.
type Repository struct{ DB DB }

func scanProvider(row pgx.Row) (domain.Provider, error) {
	var provider domain.Provider
	err := row.Scan(&provider.ID, &provider.GroupID, &provider.Title, &provider.Code,
		&provider.IsActive, &provider.WebsiteURL, &provider.IconURL, &provider.Color,
		&provider.CreatedAt, &provider.UpdatedAt)
	return provider, err
}

func optionalProvider(row pgx.Row) (*domain.Provider, error) {
	provider, err := scanProvider(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &provider, nil
}

func collectProviders(rows pgx.Rows) ([]domain.Provider, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Provider, error) {
		return scanProvider(row)
	})
}
