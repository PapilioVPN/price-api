package postgres

import (
	"context"
	_ "embed"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/domain"
)

//go:embed queries/get_by_ids.sql
var getByIDsSQL string

//go:embed queries/get_by_codes.sql
var getByCodesSQL string

//go:embed queries/list.sql
var listSQL string

//go:embed queries/count.sql
var countSQL string

// GetByIDs reads a set in one query, omitting missing and duplicate IDs.
func (r Repository) GetByIDs(ctx context.Context, ids []int64) ([]domain.Asset, error) {
	if len(ids) == 0 {
		return []domain.Asset{}, nil
	}
	rows, err := r.DB.Query(ctx, getByIDsSQL, ids)
	if err != nil {
		return nil, err
	}
	return collectAssets(rows)
}

// GetByCodes reads a set of exact case-sensitive codes in one query.
func (r Repository) GetByCodes(ctx context.Context, codes []string) ([]domain.Asset, error) {
	if len(codes) == 0 {
		return []domain.Asset{}, nil
	}
	rows, err := r.DB.Query(ctx, getByCodesSQL, codes)
	if err != nil {
		return nil, err
	}
	return collectAssets(rows)
}

// List uses two fixed queries, regardless of page size. It releases all rows before returning.
func (r Repository) List(ctx context.Context, filter domain.Filter) (domain.Page, error) {
	var page domain.Page
	if err := r.DB.QueryRow(ctx, countSQL, filter.Query, filter.IsActive).Scan(&page.Total); err != nil {
		return domain.Page{}, err
	}
	rows, err := r.DB.Query(ctx, listSQL, filter.Query, filter.IsActive, filter.Limit, filter.Offset)
	if err != nil {
		return domain.Page{}, err
	}
	page.Items, err = collectAssets(rows)
	if err != nil {
		return domain.Page{}, err
	}
	return page, nil
}
