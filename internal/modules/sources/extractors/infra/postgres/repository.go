// Package postgres owns native PostgreSQL persistence for extractor configuration.
// Single operations live in single.go; set and page reads live in collection.go.
package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
)

// DB is the native query protocol implemented by pgxpool.Pool and pgx.Tx.
type DB interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Repository borrows the caller's pool or transaction and never commits it.
type Repository struct{ DB DB }

func scanExtractor(row pgx.Row) (domain.Extractor, error) {
	var extractor domain.Extractor
	err := row.Scan(&extractor.ID, &extractor.FetcherID, &extractor.SymbolID, &extractor.Title, &extractor.Code,
		&extractor.IsActive, &extractor.Format, &extractor.Fields, &extractor.CreatedAt, &extractor.UpdatedAt)
	return extractor, err
}

func optionalExtractor(row pgx.Row) (*domain.Extractor, error) {
	extractor, err := scanExtractor(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &extractor, nil
}

func collectExtractors(rows pgx.Rows) ([]domain.Extractor, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Extractor, error) {
		return scanExtractor(row)
	})
}
