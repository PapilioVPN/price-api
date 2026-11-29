// Package postgres persists catalog symbols using native pgx queries.
// Single operations live in single.go; set and page reads live in collection.go.
package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
)

// DB is the native query protocol shared by pgxpool.Pool and pgx.Tx.
type DB interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Repository uses a process pool or caller-owned transaction and never commits it.
type Repository struct{ DB DB }

func scanSymbol(row pgx.Row) (domain.Symbol, error) {
	var symbol domain.Symbol
	err := row.Scan(&symbol.ID, &symbol.AssetID, &symbol.Title, &symbol.Code, &symbol.Currency,
		&symbol.IsActive, &symbol.Description, &symbol.Color, &symbol.IconURL, &symbol.Priority,
		&symbol.CreatedAt, &symbol.UpdatedAt)
	return symbol, err
}

func optionalSymbol(row pgx.Row) (*domain.Symbol, error) {
	symbol, err := scanSymbol(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &symbol, nil
}

func collectSymbols(rows pgx.Rows) ([]domain.Symbol, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Symbol, error) {
		return scanSymbol(row)
	})
}
