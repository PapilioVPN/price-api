package services

import (
	"context"
	"errors"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/domain"
	"github.com/PapilioVPN/price-api/internal/shared/pagination"
)

// CollectionRepository reads trusted bounded sets, including inactive assets. Missing keys
// are omitted and duplicates match once. Empty sets perform no I/O; order is unspecified.
// Pages use ascending priority/ID order and retain totals on empty pages.
type CollectionRepository interface {
	GetByIDs(context.Context, []int64) ([]domain.Asset, error)
	GetByCodes(context.Context, []string) ([]domain.Asset, error)
	List(context.Context, domain.Filter) (domain.Page, error)
}

// Collection uses independent native catalog asset collection paths, never repeated single reads.
type Collection struct{ Repository CollectionRepository }

// GetByIDs returns matching assets without promising input order; an empty set performs no I/O.
func (s Collection) GetByIDs(ctx context.Context, ids []int64) ([]domain.Asset, error) {
	if err := validation.IDs("ids", ids); err != nil {
		return nil, err
	}
	return s.Repository.GetByIDs(ctx, ids)
}

// GetByCodes matches exact case-sensitive codes and omits missing and duplicate keys.
func (s Collection) GetByCodes(ctx context.Context, codes []string) ([]domain.Asset, error) {
	if err := validation.Codes("codes", codes); err != nil {
		return nil, err
	}
	return s.Repository.GetByCodes(ctx, codes)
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
	return s.Repository.List(ctx, domain.Filter{
		Limit: input.PerPage, Offset: offset,
		Query: input.Query, IsActive: input.IsActive,
	})
}
