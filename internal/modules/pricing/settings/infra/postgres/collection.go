package postgres

import (
	"context"
	_ "embed"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
)

//go:embed queries/assets/get_by_asset_ids.sql
var getByAssetIDsSQL string

//go:embed queries/assets/get_all.sql
var getAllSQL string

//go:embed queries/assets/get_active.sql
var getActiveSQL string

// GetByAssetIDs reads one native set, including disabled schedules. Missing and
// duplicate IDs contribute no extra rows; empty input does no I/O. Order is unspecified.
func (r AssetRepository) GetByAssetIDs(ctx context.Context, assetIDs []int64) ([]domain.AssetSettings, error) {
	if len(assetIDs) == 0 {
		return []domain.AssetSettings{}, nil
	}
	rows, err := r.DB.Query(ctx, getByAssetIDsSQL, assetIDs)
	if err != nil {
		return nil, err
	}
	return collectAssetSettings(rows)
}

// GetAll returns the complete configuration set in asset-ID order, without pagination.
func (r AssetRepository) GetAll(ctx context.Context) ([]domain.AssetSettings, error) {
	rows, err := r.DB.Query(ctx, getAllSQL)
	if err != nil {
		return nil, err
	}
	return collectAssetSettings(rows)
}

// GetActive reads enabled calculator schedules in asset-ID order without pagination.
// Catalog activity and other runtime eligibility rules belong to the schedule consumer.
func (r AssetRepository) GetActive(ctx context.Context) ([]domain.AssetSettings, error) {
	rows, err := r.DB.Query(ctx, getActiveSQL)
	if err != nil {
		return nil, err
	}
	return collectAssetSettings(rows)
}
