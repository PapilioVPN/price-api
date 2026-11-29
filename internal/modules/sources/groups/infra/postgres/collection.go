package postgres

import (
	"context"
	_ "embed"

	"github.com/PapilioVPN/price-api/internal/modules/sources/groups/domain"
)

//go:embed queries/get_by_ids.sql
var getByIDsSQL string

//go:embed queries/get_by_codes.sql
var getByCodesSQL string

//go:embed queries/count.sql
var countSQL string

//go:embed queries/list.sql
var listSQL string

// GetByIDs reads one set query, omitting duplicates and misses without promising order.
// An empty input returns an empty collection without storage I/O.
func (r Repository) GetByIDs(ctx context.Context, ids []int64) ([]domain.Group, error) {
	if len(ids) == 0 {
		return []domain.Group{}, nil
	}
	rows, err := r.DB.Query(ctx, getByIDsSQL, ids)
	if err != nil {
		return nil, err
	}
	return collectGroups(rows)
}

// GetByCodes reads exact case-sensitive codes with the same set semantics as GetByIDs.
func (r Repository) GetByCodes(ctx context.Context, codes []string) ([]domain.Group, error) {
	if len(codes) == 0 {
		return []domain.Group{}, nil
	}
	rows, err := r.DB.Query(ctx, getByCodesSQL, codes)
	if err != nil {
		return nil, err
	}
	return collectGroups(rows)
}

// List reads a filtered count and ID page in two queries, regardless of size.
// Rows are materialized and released before returning.
func (r Repository) List(ctx context.Context, filter domain.Filter) (domain.Page, error) {
	var page domain.Page
	if err := r.DB.QueryRow(ctx, countSQL, filter.Query, filter.IsActive).Scan(&page.Total); err != nil {
		return domain.Page{}, err
	}
	rows, err := r.DB.Query(ctx, listSQL, filter.Query, filter.IsActive, filter.Limit, filter.Offset)
	if err != nil {
		return domain.Page{}, err
	}
	page.Items, err = collectGroups(rows)
	if err != nil {
		return domain.Page{}, err
	}
	return page, nil
}
