package services

import (
	"context"
	"fmt"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
)

type CollectionRepository interface {
	SaveMany(context.Context, []domain.Derivation) ([]domain.Derivation, error)
	GetByCodes(context.Context, []string) ([]domain.Derivation, error)
	GetBySourceAssetCodes(context.Context, []string) ([]domain.Derivation, error)
	GetAll(context.Context) ([]domain.Derivation, error)
	DeleteMany(context.Context, []string) ([]domain.Derivation, error)
}

type Collection struct {
	Repository CollectionRepository
	Assets     AssetLookup
}

// SaveMany validates the entire collection, resolves all asset references with
// one query, then submits one native set write. It never calls Single.Save.
func (s Collection) SaveMany(ctx context.Context, inputs []domain.SaveInput) ([]domain.Derivation, error) {
	if len(inputs) == 0 {
		return []domain.Derivation{}, nil
	}
	if err := validation.UniqueTargets(inputs); err != nil {
		return nil, err
	}
	values := make([]domain.Derivation, len(inputs))
	codes := make([]string, 0, len(inputs))
	seen := make(map[string]struct{}, len(inputs))
	for i, input := range inputs {
		value, err := validation.Configuration(input.AssetCode, input.Configuration)
		if err != nil {
			return nil, fmt.Errorf("derivations[%d]: %w", i, err)
		}
		values[i] = value
		for _, code := range []string{value.AssetCode, value.SourceAssetCode} {
			if _, exists := seen[code]; !exists {
				codes = append(codes, code)
				seen[code] = struct{}{}
			}
		}
	}
	assets, err := s.Assets.GetByCodes(ctx, codes)
	if err != nil {
		return nil, err
	}
	present := presentAssets(assets)
	for _, value := range values {
		if err := checkReferences(value, present); err != nil {
			return nil, err
		}
	}
	return s.Repository.SaveMany(ctx, values)
}

// GetByCodes preserves native set semantics, omitting missing/duplicate codes.
func (s Collection) GetByCodes(ctx context.Context, codes []string) ([]domain.Derivation, error) {
	if err := validation.Codes("asset_codes", codes); err != nil {
		return nil, err
	}
	return s.Repository.GetByCodes(ctx, codes)
}

func (s Collection) GetBySourceAssetCodes(ctx context.Context, codes []string) ([]domain.Derivation, error) {
	if err := validation.Codes("source_asset_codes", codes); err != nil {
		return nil, err
	}
	return s.Repository.GetBySourceAssetCodes(ctx, codes)
}

// GetAll returns the complete saved snapshot without per-record catalog reads.
func (s Collection) GetAll(ctx context.Context) ([]domain.Derivation, error) {
	return s.Repository.GetAll(ctx)
}

func (s Collection) DeleteMany(ctx context.Context, codes []string) ([]domain.Derivation, error) {
	if err := validation.Codes("asset_codes", codes); err != nil {
		return nil, err
	}
	return s.Repository.DeleteMany(ctx, codes)
}
