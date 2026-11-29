package postgres

import (
	"context"
	_ "embed"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
)

//go:embed queries/assets/save.sql
var saveAssetSQL string

//go:embed queries/assets/get_by_asset_id.sql
var getByAssetIDSQL string

//go:embed queries/assets/delete.sql
var deleteAssetSQL string

// Save inserts or replaces one asset's settings in one query. Creation time is
// preserved and supplied timestamps ignored; catalog and global settings are untouched.
// Group priorities are replaced as a whole; nil clears them to an empty list.
func (r AssetRepository) Save(ctx context.Context, settings domain.AssetSettings) (domain.AssetSettings, error) {
	saved, err := scanAssetSettings(r.DB.QueryRow(ctx, saveAssetSQL, settings.AssetID,
		settings.IsActive, settings.Interval, settings.Aggregation, settings.GroupPriorities))
	var native *pgconn.PgError
	if errors.As(err, &native) && native.Code == "23503" && native.ConstraintName == "asset_pricing_settings_asset_id_fkey" {
		err = errors.Join(domain.ErrAssetNotFound, err)
	}
	return saved, err
}

// GetByAssetID includes disabled schedules and returns nil when settings are absent.
func (r AssetRepository) GetByAssetID(ctx context.Context, assetID int64) (*domain.AssetSettings, error) {
	return optionalAssetSettings(r.DB.QueryRow(ctx, getByAssetIDSQL, assetID))
}

// Delete returns removed settings, or nil when absent, preserving the catalog asset.
func (r AssetRepository) Delete(ctx context.Context, assetID int64) (*domain.AssetSettings, error) {
	return optionalAssetSettings(r.DB.QueryRow(ctx, deleteAssetSQL, assetID))
}
