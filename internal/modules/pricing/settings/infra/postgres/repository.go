// Package postgres persists editable pricing settings with native pgx queries.
package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
)

// DB is implemented by pgxpool.Pool and pgx.Tx.
type DB interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Repository borrows the caller's pool or transaction for global settings.
// The singleton uses the internal row identity 1; this is not a configurable value.
// Repository operations never commit the caller's transaction.
type Repository struct{ DB DB }

// AssetRepository independently owns per-asset settings and native collection reads.
type AssetRepository struct{ DB DB }

func scanSettings(row pgx.Row) (domain.Settings, error) {
	var settings domain.Settings
	err := row.Scan(&settings.EngineEnabled, &settings.EngineInterval, &settings.MaxConcurrentFetches,
		&settings.CreatedAt, &settings.UpdatedAt)
	return settings, err
}

func scanAssetSettings(row pgx.Row) (domain.AssetSettings, error) {
	var settings domain.AssetSettings
	err := row.Scan(&settings.AssetID, &settings.IsActive, &settings.Interval, &settings.Aggregation, &settings.GroupPriorities,
		&settings.CreatedAt, &settings.UpdatedAt)
	return settings, err
}

func optionalAssetSettings(row pgx.Row) (*domain.AssetSettings, error) {
	settings, err := scanAssetSettings(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &settings, nil
}

func collectAssetSettings(rows pgx.Rows) ([]domain.AssetSettings, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.AssetSettings, error) {
		return scanAssetSettings(row)
	})
}
