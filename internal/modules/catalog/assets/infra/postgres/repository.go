// Package postgres implements catalog asset persistence using native pgx queries.
// Single-record operations live in single.go; set reads and pages live in collection.go.
// Repository accepts a process pool or caller-owned transaction and never commits it.
package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/domain"
)

// DB is the native query protocol shared by pgxpool.Pool and pgx.Tx.
type DB interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Repository uses a process pool or caller-owned transaction. It never commits.
type Repository struct{ DB DB }

func scanAsset(row pgx.Row) (domain.Asset, error) {
	var asset domain.Asset
	err := row.Scan(&asset.ID, &asset.Title, &asset.Code, &asset.IsActive,
		&asset.Color, &asset.IconURL, &asset.Priority, &asset.CreatedAt, &asset.UpdatedAt, &asset.IsHidden)
	return asset, err
}

func optionalAsset(row pgx.Row) (*domain.Asset, error) {
	asset, err := scanAsset(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &asset, nil
}

func collectAssets(rows pgx.Rows) ([]domain.Asset, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Asset, error) {
		return scanAsset(row)
	})
}
