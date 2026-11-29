package services

import (
	assetdomain "github.com/PapilioVPN/price-api/internal/modules/catalog/assets/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
)

func presentAssets(assets []assetdomain.Asset) map[string]struct{} {
	present := make(map[string]struct{}, len(assets))
	for _, asset := range assets {
		present[asset.Code] = struct{}{}
	}
	return present
}

func checkReferences(value domain.Derivation, present map[string]struct{}) error {
	if _, exists := present[value.AssetCode]; !exists {
		return domain.ErrAssetNotFound
	}
	if _, exists := present[value.SourceAssetCode]; !exists {
		return domain.ErrSourceAssetNotFound
	}
	return nil
}
