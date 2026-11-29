package services

import (
	"context"
	"errors"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/domain"
	"github.com/PapilioVPN/price-api/internal/shared/pagination"
)

// CollectionRepository reads native sets and pages, including inactive definitions.
// Set results omit missing/duplicate keys without promising input order.
// Pages use priority/ID order and preserve the filtered total on empty pages.
type CollectionRepository interface {
	GetByIDs(context.Context, []int64) ([]domain.Bubble, error)
	GetByCodes(context.Context, []string) ([]domain.Bubble, error)
	List(context.Context, domain.Filter) (domain.Page, error)
}

// Collection uses independent set and page operations rather than repeated single reads.
type Collection struct{ Repository CollectionRepository }

// GetByIDs returns matching definitions; an empty input performs no storage I/O.
func (s Collection) GetByIDs(ctx context.Context, ids []int64) ([]domain.Bubble, error) {
	if err := validation.IDs("ids", ids); err != nil {
		return nil, err
	}
	return s.Repository.GetByIDs(ctx, ids)
}

// GetByCodes matches exact codes, omitting missing and duplicate keys.
func (s Collection) GetByCodes(ctx context.Context, codes []string) ([]domain.Bubble, error) {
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
