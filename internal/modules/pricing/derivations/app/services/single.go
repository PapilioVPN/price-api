// Package services manages asset derivation settings independently of valuation.
package services

import (
	"context"

	assetdomain "github.com/PapilioVPN/price-api/internal/modules/catalog/assets/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
)

type SingleRepository interface {
	Save(context.Context, domain.Derivation) (domain.Derivation, error)
	GetByCode(context.Context, string) (*domain.Derivation, error)
	GetBySourceAssetCode(context.Context, string) ([]domain.Derivation, error)
	Delete(context.Context, string) (*domain.Derivation, error)
}

type AssetLookup interface {
	GetByCodes(context.Context, []string) ([]assetdomain.Asset, error)
}

type Single struct {
	Repository SingleRepository
	Assets     AssetLookup
}

// Save validates the complete configuration before writing. The two asset
// references use one set lookup, including inactive definitions.
func (s Single) Save(ctx context.Context, code string, input domain.Configuration) (domain.Derivation, error) {
	value, err := validation.Configuration(code, input)
	if err != nil {
		return domain.Derivation{}, err
	}
	assets, err := s.Assets.GetByCodes(ctx, []string{value.AssetCode, value.SourceAssetCode})
	if err != nil {
		return domain.Derivation{}, err
	}
	if err := checkReferences(value, presentAssets(assets)); err != nil {
		return domain.Derivation{}, err
	}
	return s.Repository.Save(ctx, value)
}

// GetByCode reads saved settings even when their catalog definitions are absent.
func (s Single) GetByCode(ctx context.Context, code string) (domain.Derivation, error) {
	if err := validation.Code("asset_code", code); err != nil {
		return domain.Derivation{}, err
	}
	return require(s.Repository.GetByCode(ctx, code))
}

// GetBySourceAssetCode returns every saved destination using the source code.
func (s Single) GetBySourceAssetCode(ctx context.Context, code string) ([]domain.Derivation, error) {
	if err := validation.Code("source_asset_code", code); err != nil {
		return nil, err
	}
	return s.Repository.GetBySourceAssetCode(ctx, code)
}

// Delete removes configuration only, without catalog lookups or mutations.
func (s Single) Delete(ctx context.Context, code string) (domain.Derivation, error) {
	if err := validation.Code("asset_code", code); err != nil {
		return domain.Derivation{}, err
	}
	return require(s.Repository.Delete(ctx, code))
}

func require(value *domain.Derivation, err error) (domain.Derivation, error) {
	if err != nil {
		return domain.Derivation{}, err
	}
	if value == nil {
		return domain.Derivation{}, domain.ErrNotFound
	}
	return *value, nil
}
