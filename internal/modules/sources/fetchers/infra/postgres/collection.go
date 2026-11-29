package postgres

import (
	"context"
	_ "embed"

	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/domain"
)

//go:embed queries/get_by_ids.sql
var getByIDsSQL string

//go:embed queries/get_by_codes.sql
var getByCodesSQL string

//go:embed queries/get_by_provider_id.sql
var getByProviderIDSQL string

//go:embed queries/get_by_provider_ids.sql
var getByProviderIDsSQL string

//go:embed queries/list.sql
var listSQL string

//go:embed queries/count.sql
var countSQL string

//go:embed queries/get_active.sql
var getActiveSQL string

// GetActive materializes every active fetcher in ID order through one query.
// Activity here belongs to the fetcher; provider eligibility is a separate policy.
func (r Repository) GetActive(ctx context.Context) ([]domain.Fetcher, error) {
	rows, err := r.DB.Query(ctx, getActiveSQL)
	if err != nil {
		return nil, err
	}
	return collectFetchers(rows)
}

// GetByIDs reads one set query, omitting missing and duplicate IDs.
// Results include inactive definitions and do not promise an order.
func (r Repository) GetByIDs(ctx context.Context, ids []int64) ([]domain.Fetcher, error) {
	if len(ids) == 0 {
		return []domain.Fetcher{}, nil
	}
	rows, err := r.DB.Query(ctx, getByIDsSQL, ids)
	if err != nil {
		return nil, err
	}
	return collectFetchers(rows)
}

// GetByCodes reads exact codes in one query, omitting missing and duplicate codes.
func (r Repository) GetByCodes(ctx context.Context, codes []string) ([]domain.Fetcher, error) {
	if len(codes) == 0 {
		return []domain.Fetcher{}, nil
	}
	rows, err := r.DB.Query(ctx, getByCodesSQL, codes)
	if err != nil {
		return nil, err
	}
	return collectFetchers(rows)
}

// GetByProviderID reads one provider's definitions, including inactive ones, in ID order.
func (r Repository) GetByProviderID(ctx context.Context, providerID int64) ([]domain.Fetcher, error) {
	rows, err := r.DB.Query(ctx, getByProviderIDSQL, providerID)
	if err != nil {
		return nil, err
	}
	return collectFetchers(rows)
}

// GetByProviderIDs reads several providers' definitions in one query.
// Each result retains ProviderID; missing/duplicate inputs add no rows. Order is unspecified.
func (r Repository) GetByProviderIDs(ctx context.Context, providerIDs []int64) ([]domain.Fetcher, error) {
	if len(providerIDs) == 0 {
		return []domain.Fetcher{}, nil
	}
	rows, err := r.DB.Query(ctx, getByProviderIDsSQL, providerIDs)
	if err != nil {
		return nil, err
	}
	return collectFetchers(rows)
}

// List reads the matching total and ID-ordered page in two queries.
func (r Repository) List(ctx context.Context, filter domain.Filter) (domain.Page, error) {
	var page domain.Page
	if err := r.DB.QueryRow(ctx, countSQL, filter.ProviderID, filter.Query, filter.IsActive).Scan(&page.Total); err != nil {
		return domain.Page{}, err
	}
	rows, err := r.DB.Query(ctx, listSQL, filter.ProviderID, filter.Query, filter.IsActive, filter.Limit, filter.Offset)
	if err != nil {
		return domain.Page{}, err
	}
	page.Items, err = collectFetchers(rows)
	if err != nil {
		return domain.Page{}, err
	}
	return page, nil
}
