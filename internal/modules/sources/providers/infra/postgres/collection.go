package postgres

import (
	"context"
	_ "embed"

	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
)

//go:embed queries/get_by_ids.sql
var getByIDsSQL string

//go:embed queries/get_by_codes.sql
var getByCodesSQL string

//go:embed queries/get_by_group_id.sql
var getByGroupIDSQL string

//go:embed queries/get_by_group_ids.sql
var getByGroupIDsSQL string

//go:embed queries/exists_by_group_id.sql
var existsByGroupIDSQL string

//go:embed queries/list.sql
var listSQL string

//go:embed queries/count.sql
var countSQL string

// GetByIDs reads a set in one query, omitting missing and duplicate IDs.
// Results include inactive providers and do not promise an order.
func (r Repository) GetByIDs(ctx context.Context, ids []int64) ([]domain.Provider, error) {
	if len(ids) == 0 {
		return []domain.Provider{}, nil
	}
	rows, err := r.DB.Query(ctx, getByIDsSQL, ids)
	if err != nil {
		return nil, err
	}
	return collectProviders(rows)
}

// GetByCodes reads exact codes in one query, omitting missing and duplicate codes.
func (r Repository) GetByCodes(ctx context.Context, codes []string) ([]domain.Provider, error) {
	if len(codes) == 0 {
		return []domain.Provider{}, nil
	}
	rows, err := r.DB.Query(ctx, getByCodesSQL, codes)
	if err != nil {
		return nil, err
	}
	return collectProviders(rows)
}

// GetByGroupID reads one group's providers, including inactive ones, in ID order.
func (r Repository) GetByGroupID(ctx context.Context, groupID int64) ([]domain.Provider, error) {
	rows, err := r.DB.Query(ctx, getByGroupIDSQL, groupID)
	if err != nil {
		return nil, err
	}
	return collectProviders(rows)
}

// GetByGroupIDs reads several groups' providers in one query, with no ordering promise.
// Each provider retains its GroupID; missing and duplicate groups add no rows.
func (r Repository) GetByGroupIDs(ctx context.Context, groupIDs []int64) ([]domain.Provider, error) {
	if len(groupIDs) == 0 {
		return []domain.Provider{}, nil
	}
	rows, err := r.DB.Query(ctx, getByGroupIDsSQL, groupIDs)
	if err != nil {
		return nil, err
	}
	return collectProviders(rows)
}

// ExistsByGroupID reports usage regardless of the provider's active state.
func (r Repository) ExistsByGroupID(ctx context.Context, groupID int64) (bool, error) {
	var found bool
	err := r.DB.QueryRow(ctx, existsByGroupIDSQL, groupID).Scan(&found)
	return found, err
}

// List reads the matching total and ID-ordered page in two queries.
func (r Repository) List(ctx context.Context, filter domain.Filter) (domain.Page, error) {
	var page domain.Page
	if err := r.DB.QueryRow(ctx, countSQL, filter.GroupID, filter.Query, filter.IsActive).Scan(&page.Total); err != nil {
		return domain.Page{}, err
	}
	rows, err := r.DB.Query(ctx, listSQL, filter.GroupID, filter.Query, filter.IsActive, filter.Limit, filter.Offset)
	if err != nil {
		return domain.Page{}, err
	}
	page.Items, err = collectProviders(rows)
	if err != nil {
		return domain.Page{}, err
	}
	return page, nil
}
