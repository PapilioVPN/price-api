package services

import (
	"context"
	"errors"

	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/domain"
	"github.com/PapilioVPN/price-api/internal/shared/pagination"
)

// CollectionRepository reads native sets, provider children and pages.
// Sets omit missing/duplicate keys and skip I/O when empty; order is unspecified.
// One-provider reads and pages include inactive definitions and use ID ordering.
type CollectionRepository interface {
	GetActive(context.Context) ([]domain.Fetcher, error)
	GetByIDs(context.Context, []int64) ([]domain.Fetcher, error)
	GetByCodes(context.Context, []string) ([]domain.Fetcher, error)
	GetByProviderID(context.Context, int64) ([]domain.Fetcher, error)
	GetByProviderIDs(context.Context, []int64) ([]domain.Fetcher, error)
	List(context.Context, domain.Filter) (domain.Page, error)
}

// Collection owns set, provider-membership and page reads.
type Collection struct{ Repository CollectionRepository }

// GetActive reads all active definitions without a page-size cutoff or per-item reads.
func (s Collection) GetActive(ctx context.Context) ([]domain.Fetcher, error) {
	return s.Repository.GetActive(ctx)
}

// GetByIDs reads matching definitions without repeated single reads.
func (s Collection) GetByIDs(ctx context.Context, ids []int64) ([]domain.Fetcher, error) {
	if err := validation.IDs("ids", ids); err != nil {
		return nil, err
	}
	return s.Repository.GetByIDs(ctx, ids)
}

// GetByCodes matches exact codes, omitting missing and duplicate keys.
func (s Collection) GetByCodes(ctx context.Context, codes []string) ([]domain.Fetcher, error) {
	if err := validation.Codes("codes", codes); err != nil {
		return nil, err
	}
	return s.Repository.GetByCodes(ctx, codes)
}

// GetByProviderID returns one provider's definitions; a missing provider contributes no rows.
func (s Collection) GetByProviderID(ctx context.Context, providerID int64) ([]domain.Fetcher, error) {
	if err := validation.ID("provider_id", providerID); err != nil {
		return nil, err
	}
	return s.Repository.GetByProviderID(ctx, providerID)
}

// GetByProviderIDs reads several providers' definitions through one native set operation.
func (s Collection) GetByProviderIDs(ctx context.Context, providerIDs []int64) ([]domain.Fetcher, error) {
	if err := validation.IDs("provider_ids", providerIDs); err != nil {
		return nil, err
	}
	return s.Repository.GetByProviderIDs(ctx, providerIDs)
}

// List converts application page numbers to storage bounds and retains filtered totals.
func (s Collection) List(ctx context.Context, input domain.ListInput) (domain.Page, error) {
	offset, err := pagination.Offset(input.Page, input.PerPage)
	if err != nil {
		field := "page"
		if errors.Is(err, pagination.ErrPerPage) {
			field = "per_page"
		}
		return domain.Page{}, &domain.ValidationError{Field: field, Cause: err}
	}
	if input.ProviderID != nil {
		if err := validation.ID("provider_id", *input.ProviderID); err != nil {
			return domain.Page{}, err
		}
	}
	return s.Repository.List(ctx, domain.Filter{
		Limit: input.PerPage, Offset: offset, ProviderID: input.ProviderID,
		Query: input.Query, IsActive: input.IsActive,
	})
}
