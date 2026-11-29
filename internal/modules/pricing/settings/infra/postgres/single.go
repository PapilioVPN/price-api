package postgres

import (
	"context"
	_ "embed"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
)

//go:embed queries/settings/get.sql
var getSQL string

//go:embed queries/settings/save.sql
var saveSQL string

// Get returns nil before global settings have been explicitly configured.
func (r Repository) Get(ctx context.Context) (*domain.Settings, error) {
	settings, err := scanSettings(r.DB.QueryRow(ctx, getSQL))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &settings, nil
}

// Save replaces the complete global configuration in one query, preserving creation time.
// The owning application service validates supplied values; storage invents no defaults.
func (r Repository) Save(ctx context.Context, settings domain.Settings) (domain.Settings, error) {
	return scanSettings(r.DB.QueryRow(ctx, saveSQL, settings.EngineEnabled,
		settings.EngineInterval, settings.MaxConcurrentFetches))
}
