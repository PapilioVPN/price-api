package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
)

// AssetCollectionRepository reads native sets and complete settings/schedule collections.
type AssetCollectionRepository interface {
	GetByAssetIDs(context.Context, []int64) ([]domain.AssetSettings, error)
	GetAll(context.Context) ([]domain.AssetSettings, error)
	GetActive(context.Context) ([]domain.AssetSettings, error)
}

// AssetCollection reads configuration sets without repeatedly calling single operations.
type AssetCollection struct{ Repository AssetCollectionRepository }

// GetByAssetIDs omits missing/duplicate IDs and uses no storage I/O for an empty set.
func (s AssetCollection) GetByAssetIDs(ctx context.Context, assetIDs []int64) ([]domain.AssetSettings, error) {
	if err := validation.IDs("asset_ids", assetIDs); err != nil {
		return nil, err
	}
	return s.Repository.GetByAssetIDs(ctx, assetIDs)
}

// GetAll includes disabled schedules and preserves asset-ID order without pagination.
func (s AssetCollection) GetAll(ctx context.Context) ([]domain.AssetSettings, error) {
	return s.Repository.GetAll(ctx)
}

// GetActive reads enabled schedule definitions; runtime asset/group eligibility is separate.
func (s AssetCollection) GetActive(ctx context.Context) ([]domain.AssetSettings, error) {
	return s.Repository.GetActive(ctx)
}
