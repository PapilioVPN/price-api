// Package postgres owns native PostgreSQL persistence for fetcher configuration.
// Single operations live in single.go; set and page reads live in collection.go.
package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/domain"
)

// DB is the native query protocol implemented by pgxpool.Pool and pgx.Tx.
type DB interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Repository borrows the caller's pool or transaction and never commits it.
type Repository struct{ DB DB }

func scanFetcher(row pgx.Row) (domain.Fetcher, error) {
	var fetcher domain.Fetcher
	err := row.Scan(&fetcher.ID, &fetcher.ProviderID, &fetcher.Title, &fetcher.Code,
		&fetcher.IsActive, &fetcher.Request, &fetcher.PollInterval, &fetcher.CreatedAt, &fetcher.UpdatedAt)
	return fetcher, err
}

func optionalFetcher(row pgx.Row) (*domain.Fetcher, error) {
	fetcher, err := scanFetcher(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &fetcher, nil
}

func collectFetchers(rows pgx.Rows) ([]domain.Fetcher, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Fetcher, error) {
		return scanFetcher(row)
	})
}
