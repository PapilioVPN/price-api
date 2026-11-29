package postgres

import (
	"context"
	_ "embed"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
)

//go:embed queries/save_many.sql
var saveManySQL string

//go:embed queries/delete_many.sql
var deleteManySQL string

//go:embed queries/get_by_codes.sql
var getByCodesSQL string

//go:embed queries/get_by_source_asset_codes.sql
var getBySourceAssetCodesSQL string

//go:embed queries/get_all.sql
var getAllSQL string

// SaveMany replaces configurations with one native set statement, without calling
// Save. Duplicate destination codes return the native PostgreSQL cardinality error.
// Result order is unspecified; empty input performs no I/O.
func (r Repository) SaveMany(ctx context.Context, values []domain.Derivation) ([]domain.Derivation, error) {
	if len(values) == 0 {
		return []domain.Derivation{}, nil
	}
	codes := make([]string, len(values))
	sources := make([]string, len(values))
	multipliers := make([]string, len(values))
	divisors := make([]string, len(values))
	increments := make([]int64, len(values))
	for i, value := range values {
		codes[i], sources[i] = value.AssetCode, value.SourceAssetCode
		multipliers[i], divisors[i], increments[i] = value.Multiplier, value.Divisor, value.RoundingIncrement
	}
	rows, err := r.DB.Query(ctx, saveManySQL, codes, sources, multipliers, divisors, increments)
	if err != nil {
		return nil, err
	}
	return collectDerivations(rows)
}

// DeleteMany removes a set of destination configurations with one query.
// Missing and duplicate codes add no rows; result order is unspecified.
func (r Repository) DeleteMany(ctx context.Context, codes []string) ([]domain.Derivation, error) {
	if len(codes) == 0 {
		return []domain.Derivation{}, nil
	}
	rows, err := r.DB.Query(ctx, deleteManySQL, codes)
	if err != nil {
		return nil, err
	}
	return collectDerivations(rows)
}

// GetByCodes reads a native set of exact destination codes. Missing and duplicate
// codes add no rows; result order is unspecified. Empty input performs no I/O.
func (r Repository) GetByCodes(ctx context.Context, codes []string) ([]domain.Derivation, error) {
	if len(codes) == 0 {
		return []domain.Derivation{}, nil
	}
	rows, err := r.DB.Query(ctx, getByCodesSQL, codes)
	if err != nil {
		return nil, err
	}
	return collectDerivations(rows)
}

// GetBySourceAssetCodes reads every destination for a native set of exact source
// codes without a page cutoff. Empty input performs no I/O; order is unspecified.
func (r Repository) GetBySourceAssetCodes(ctx context.Context, codes []string) ([]domain.Derivation, error) {
	if len(codes) == 0 {
		return []domain.Derivation{}, nil
	}
	rows, err := r.DB.Query(ctx, getBySourceAssetCodesSQL, codes)
	if err != nil {
		return nil, err
	}
	return collectDerivations(rows)
}

// GetAll returns the complete destination-code-ordered configuration snapshot.
func (r Repository) GetAll(ctx context.Context) ([]domain.Derivation, error) {
	rows, err := r.DB.Query(ctx, getAllSQL)
	if err != nil {
		return nil, err
	}
	return collectDerivations(rows)
}
