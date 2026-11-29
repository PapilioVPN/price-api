// Package postgres implements independent bubble definition storage with pgx.
// Single-record operations live in single.go; set reads and pages in collection.go.
package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/domain"
)

// DB is the query protocol implemented by pgxpool.Pool and pgx.Tx.
type DB interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Repository uses the caller's pool or transaction and never commits it.
// Storage errors, including conflicts and cancellation, retain their native causes.
type Repository struct{ DB DB }

func scanBubble(row pgx.Row) (domain.Bubble, error) {
	var bubble domain.Bubble
	err := row.Scan(&bubble.ID, &bubble.Title, &bubble.Code, &bubble.IsActive,
		&bubble.Color, &bubble.IconURL, &bubble.Priority, &bubble.CreatedAt, &bubble.UpdatedAt)
	return bubble, err
}

func optionalBubble(row pgx.Row) (*domain.Bubble, error) {
	bubble, err := scanBubble(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &bubble, nil
}

func collectBubbles(rows pgx.Rows) ([]domain.Bubble, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Bubble, error) {
		return scanBubble(row)
	})
}
