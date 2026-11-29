package postgres

import (
	"context"
	_ "embed"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
)

//go:embed queries/save.sql
var saveSQL string

//go:embed queries/get_by_code.sql
var getByCodeSQL string

//go:embed queries/delete.sql
var deleteSQL string

//go:embed queries/get_by_source_asset_code.sql
var getBySourceAssetCodeSQL string

// Save replaces all configuration fields in one query. Supplied timestamps are
// ignored; creation time is preserved. Numeric and reference policy belongs to Go.
func (r Repository) Save(ctx context.Context, value domain.Derivation) (domain.Derivation, error) {
	return scanDerivation(r.DB.QueryRow(ctx, saveSQL, value.AssetCode, value.SourceAssetCode,
		value.Multiplier, value.Divisor, value.RoundingIncrement))
}

// GetByCode uses the exact destination code and returns nil when absent.
func (r Repository) GetByCode(ctx context.Context, code string) (*domain.Derivation, error) {
	return optionalDerivation(r.DB.QueryRow(ctx, getByCodeSQL, code))
}

// Delete removes only the derivation configuration and returns nil when absent.
func (r Repository) Delete(ctx context.Context, code string) (*domain.Derivation, error) {
	return optionalDerivation(r.DB.QueryRow(ctx, deleteSQL, code))
}

// GetBySourceAssetCode returns every destination using this exact source code,
// ordered by destination code, without filtering catalog activity or paging.
func (r Repository) GetBySourceAssetCode(ctx context.Context, code string) ([]domain.Derivation, error) {
	rows, err := r.DB.Query(ctx, getBySourceAssetCodeSQL, code)
	if err != nil {
		return nil, err
	}
	return collectDerivations(rows)
}
