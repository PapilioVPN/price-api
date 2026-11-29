package services

import (
	"context"
	"errors"

	"github.com/PapilioVPN/price-api/internal/modules/sources/extractors/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
	"github.com/PapilioVPN/price-api/internal/shared/pagination"
)

// CollectionRepository reads native sets, fetcher/symbol children and pages.
// Sets omit missing/duplicate keys and skip I/O when empty; order is unspecified.
// Single-parent reads and pages include inactive definitions and use ID ordering.
type CollectionRepository interface {
	GetByIDs(context.Context, []int64) ([]domain.Extractor, error)
	GetByCodes(context.Context, []string) ([]domain.Extractor, error)
	GetByFetcherID(context.Context, int64) ([]domain.Extractor, error)
	GetByFetcherIDs(context.Context, []int64) ([]domain.Extractor, error)
	GetBySymbolID(context.Context, int64) ([]domain.Extractor, error)
	GetBySymbolIDs(context.Context, []int64) ([]domain.Extractor, error)
	List(context.Context, domain.Filter) (domain.Page, error)
}

// Collection owns set, parent-membership and page reads.
type Collection struct{ Repository CollectionRepository }

// GetByIDs reads matching definitions without repeated single reads.
func (s Collection) GetByIDs(ctx context.Context, ids []int64) ([]domain.Extractor, error) {
	if err := validation.IDs("ids", ids); err != nil {
		return nil, err
	}
	return s.Repository.GetByIDs(ctx, ids)
}

// GetByCodes matches exact codes, omitting missing and duplicate keys.
func (s Collection) GetByCodes(ctx context.Context, codes []string) ([]domain.Extractor, error) {
	if err := validation.Codes("codes", codes); err != nil {
		return nil, err
	}
	return s.Repository.GetByCodes(ctx, codes)
}

// GetByFetcherID returns one fetcher's definitions; a missing fetcher contributes no rows.
func (s Collection) GetByFetcherID(ctx context.Context, fetcherID int64) ([]domain.Extractor, error) {
	if err := validation.ID("fetcher_id", fetcherID); err != nil {
		return nil, err
	}
	return s.Repository.GetByFetcherID(ctx, fetcherID)
}

// GetByFetcherIDs reads several fetchers' definitions through one native set operation.
func (s Collection) GetByFetcherIDs(ctx context.Context, fetcherIDs []int64) ([]domain.Extractor, error) {
	if err := validation.IDs("fetcher_ids", fetcherIDs); err != nil {
		return nil, err
	}
	return s.Repository.GetByFetcherIDs(ctx, fetcherIDs)
}

// GetBySymbolID returns one symbol's definitions; a missing symbol contributes no rows.
func (s Collection) GetBySymbolID(ctx context.Context, symbolID int64) ([]domain.Extractor, error) {
	if err := validation.ID("symbol_id", symbolID); err != nil {
		return nil, err
	}
	return s.Repository.GetBySymbolID(ctx, symbolID)
}

// GetBySymbolIDs reads several symbols' definitions through one native set operation.
func (s Collection) GetBySymbolIDs(ctx context.Context, symbolIDs []int64) ([]domain.Extractor, error) {
	if err := validation.IDs("symbol_ids", symbolIDs); err != nil {
		return nil, err
	}
	return s.Repository.GetBySymbolIDs(ctx, symbolIDs)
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
	if input.FetcherID != nil {
		if err := validation.ID("fetcher_id", *input.FetcherID); err != nil {
			return domain.Page{}, err
		}
	}
	if input.SymbolID != nil {
		if err := validation.ID("symbol_id", *input.SymbolID); err != nil {
			return domain.Page{}, err
		}
	}
	return s.Repository.List(ctx, domain.Filter{
		Limit: input.PerPage, Offset: offset, FetcherID: input.FetcherID, SymbolID: input.SymbolID,
		Query: input.Query, IsActive: input.IsActive,
	})
}
