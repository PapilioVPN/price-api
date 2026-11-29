// Package postgres stores source groups through native pgx queries.
// Single-record operations and collection reads have independent paths.
package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/sources/groups/domain"
)

// DB is implemented by pgxpool.Pool and pgx.Tx.
type DB interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Repository borrows the caller's pool or transaction and never commits it.
type Repository struct{ DB DB }

func scanGroup(row pgx.Row) (domain.Group, error) {
	var group domain.Group
	err := row.Scan(&group.ID, &group.Title, &group.Code, &group.IsActive, &group.CreatedAt, &group.UpdatedAt)
	return group, err
}

func optionalGroup(row pgx.Row) (*domain.Group, error) {
	group, err := scanGroup(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &group, nil
}

func collectGroups(rows pgx.Rows) ([]domain.Group, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Group, error) {
		return scanGroup(row)
	})
}
