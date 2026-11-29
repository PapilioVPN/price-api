package services

import (
	"context"
	"errors"

	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
	"github.com/PapilioVPN/price-api/internal/shared/pagination"
)

// CollectionRepository reads native sets, group children and pages.
// Sets omit missing/duplicate keys and skip I/O when empty; order is unspecified.
// Group child reads and pages include inactive providers and use ID ordering.
type CollectionRepository interface {
	GetByIDs(context.Context, []int64) ([]domain.Provider, error)
	GetByCodes(context.Context, []string) ([]domain.Provider, error)
	GetByGroupID(context.Context, int64) ([]domain.Provider, error)
	GetByGroupIDs(context.Context, []int64) ([]domain.Provider, error)
	List(context.Context, domain.Filter) (domain.Page, error)
}

// Collection owns provider set, group-membership and page reads.
type Collection struct{ Repository CollectionRepository }

// GetByIDs reads matching providers without repeated single reads.
func (s Collection) GetByIDs(ctx context.Context, ids []int64) ([]domain.Provider, error) {
	if err := validation.IDs("ids", ids); err != nil {
		return nil, err
	}
	return s.Repository.GetByIDs(ctx, ids)
}

// GetByCodes matches exact codes, omitting missing and duplicate keys.
func (s Collection) GetByCodes(ctx context.Context, codes []string) ([]domain.Provider, error) {
	if err := validation.Codes("codes", codes); err != nil {
		return nil, err
	}
	return s.Repository.GetByCodes(ctx, codes)
}

// GetByGroupID returns one group's providers; a missing group contributes no rows.
func (s Collection) GetByGroupID(ctx context.Context, groupID int64) ([]domain.Provider, error) {
	if err := validation.ID("group_id", groupID); err != nil {
		return nil, err
	}
	return s.Repository.GetByGroupID(ctx, groupID)
}

// GetByGroupIDs reads several groups' providers through one native set operation.
func (s Collection) GetByGroupIDs(ctx context.Context, groupIDs []int64) ([]domain.Provider, error) {
	if err := validation.IDs("group_ids", groupIDs); err != nil {
		return nil, err
	}
	return s.Repository.GetByGroupIDs(ctx, groupIDs)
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
	if input.GroupID != nil {
		if err := validation.ID("group_id", *input.GroupID); err != nil {
			return domain.Page{}, err
		}
	}
	return s.Repository.List(ctx, domain.Filter{
		Limit: input.PerPage, Offset: offset, GroupID: input.GroupID,
		Query: input.Query, IsActive: input.IsActive,
	})
}
