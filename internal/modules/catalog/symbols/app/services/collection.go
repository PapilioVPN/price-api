package services

import (
	"context"
	"errors"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	"github.com/PapilioVPN/price-api/internal/shared/pagination"
)

// CollectionRepository reads symbols without repeated single operations.
// Sets omit missing/duplicate keys without promising order and skip I/O when empty.
// Asset child reads and pages include inactive symbols and use priority/ID ordering.
type CollectionRepository interface {
	GetByIDs(context.Context, []int64) ([]domain.Symbol, error)
	GetByCodes(context.Context, []string) ([]domain.Symbol, error)
	GetByAssetID(context.Context, int64) ([]domain.Symbol, error)
	GetByAssetIDs(context.Context, []int64) ([]domain.Symbol, error)
	List(context.Context, domain.Filter) (domain.Page, error)
}

// Collection owns symbol set, asset-membership and page reads.
type Collection struct{ Repository CollectionRepository }

// GetByIDs reads matching symbols, omitting missing and duplicate IDs.
func (s Collection) GetByIDs(ctx context.Context, ids []int64) ([]domain.Symbol, error) {
	if err := validation.IDs("ids", ids); err != nil {
		return nil, err
	}
	return s.Repository.GetByIDs(ctx, ids)
}

// GetByCodes matches exact case-sensitive codes, omitting missing and duplicate keys.
func (s Collection) GetByCodes(ctx context.Context, codes []string) ([]domain.Symbol, error) {
	if err := validation.Codes("codes", codes); err != nil {
		return nil, err
	}
	return s.Repository.GetByCodes(ctx, codes)
}

// GetByAssetID returns an asset's symbols; an absent asset contributes no records.
func (s Collection) GetByAssetID(ctx context.Context, assetID int64) ([]domain.Symbol, error) {
	if err := validation.ID("asset_id", assetID); err != nil {
		return nil, err
	}
	return s.Repository.GetByAssetID(ctx, assetID)
}

// GetByAssetIDs reads symbols for several assets through one native set operation.
func (s Collection) GetByAssetIDs(ctx context.Context, assetIDs []int64) ([]domain.Symbol, error) {
	if err := validation.IDs("asset_ids", assetIDs); err != nil {
		return nil, err
	}
	return s.Repository.GetByAssetIDs(ctx, assetIDs)
}

// List converts application page numbers to repository bounds and retains filtered totals.
func (s Collection) List(ctx context.Context, input domain.ListInput) (domain.Page, error) {
	offset, err := pagination.Offset(input.Page, input.PerPage)
	if err != nil {
		field := "page"
		if errors.Is(err, pagination.ErrPerPage) {
			field = "per_page"
		}
		return domain.Page{}, &domain.ValidationError{Field: field, Cause: err}
	}

	if input.AssetID != nil {
		if err := validation.ID("asset_id", *input.AssetID); err != nil {
			return domain.Page{}, err
		}
	}
	return s.Repository.List(ctx, domain.Filter{
		Limit: input.PerPage, Offset: offset, AssetID: input.AssetID,
		Query: input.Query, IsActive: input.IsActive,
	})
}
