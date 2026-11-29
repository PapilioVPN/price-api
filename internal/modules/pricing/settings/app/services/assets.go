package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	groupdomain "github.com/PapilioVPN/price-api/internal/modules/sources/groups/domain"
)

// AssetSingleRepository owns independent single-asset configuration operations.
type AssetSingleRepository interface {
	Save(context.Context, domain.AssetSettings) (domain.AssetSettings, error)
	GetByAssetID(context.Context, int64) (*domain.AssetSettings, error)
	Delete(context.Context, int64) (*domain.AssetSettings, error)
}

// GroupLookup resolves every selected group in one native set read, including
// inactive definitions. Runtime eligibility does not change configuration identity.
type GroupLookup interface {
	GetByCodes(context.Context, []string) ([]groupdomain.Group, error)
}

// AssetSingle manages one asset's schedule, aggregation and selected group priorities.
type AssetSingle struct {
	Repository AssetSingleRepository
	Groups     GroupLookup
}

// Save replaces the complete configuration after validating it and resolving group
// codes in one read. The asset FK identifies missing owners without an asset preread.
// No cache, scheduler or calculator side effect occurs in this operation.
func (s AssetSingle) Save(ctx context.Context, assetID int64, input domain.AssetConfiguration) (domain.AssetSettings, error) {
	if err := validation.ID("asset_id", assetID); err != nil {
		return domain.AssetSettings{}, err
	}
	if err := validation.AssetConfiguration(input); err != nil {
		return domain.AssetSettings{}, err
	}
	if len(input.GroupPriorities) > 0 {
		codes := make([]string, len(input.GroupPriorities))
		for i, group := range input.GroupPriorities {
			codes[i] = group.GroupCode
		}
		groups, err := s.Groups.GetByCodes(ctx, codes)
		if err != nil {
			return domain.AssetSettings{}, err
		}
		if len(groups) != len(codes) {
			return domain.AssetSettings{}, domain.ErrGroupNotFound
		}
	}
	return s.Repository.Save(ctx, domain.AssetSettings{AssetID: assetID, IsActive: input.IsActive,
		Interval: input.Interval, Aggregation: input.Aggregation, GroupPriorities: input.GroupPriorities})
}

// GetByAssetID includes disabled configurations and requires an existing settings record.
func (s AssetSingle) GetByAssetID(ctx context.Context, assetID int64) (domain.AssetSettings, error) {
	if err := validation.ID("asset_id", assetID); err != nil {
		return domain.AssetSettings{}, err
	}
	return requireAssetSettings(s.Repository.GetByAssetID(ctx, assetID))
}

// Delete removes only pricing settings, preserving the asset and source groups.
func (s AssetSingle) Delete(ctx context.Context, assetID int64) (domain.AssetSettings, error) {
	if err := validation.ID("asset_id", assetID); err != nil {
		return domain.AssetSettings{}, err
	}
	return requireAssetSettings(s.Repository.Delete(ctx, assetID))
}

func requireAssetSettings(settings *domain.AssetSettings, err error) (domain.AssetSettings, error) {
	if err != nil {
		return domain.AssetSettings{}, err
	}
	if settings == nil {
		return domain.AssetSettings{}, domain.ErrNotFound
	}
	return *settings, nil
}
