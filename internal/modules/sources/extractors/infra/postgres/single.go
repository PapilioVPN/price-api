package postgres

import (
	"context"
	_ "embed"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/sources/extractors/domain"
)

//go:embed queries/create.sql
var createSQL string

//go:embed queries/get_by_id.sql
var getByIDSQL string

//go:embed queries/get_by_code.sql
var getByCodeSQL string

//go:embed queries/update.sql
var updateSQL string

//go:embed queries/patch.sql
var patchSQL string

//go:embed queries/delete.sql
var deleteSQL string

// Create stores one mapping under an existing fetcher and symbol without executing it.
func (r Repository) Create(ctx context.Context, fetcherID, symbolID int64, code string, profile domain.Profile) (domain.Extractor, error) {
	extractor, err := scanExtractor(r.DB.QueryRow(ctx, createSQL, fetcherID, symbolID, code,
		profile.Title, profile.IsActive, profile.Format, profile.Fields))
	var failure *pgconn.PgError
	if errors.As(err, &failure) {
		if failure.Code == "23505" && failure.ConstraintName == "extractors_code_key" {
			return extractor, errors.Join(domain.ErrCodeConflict, err)
		}
		if failure.Code == "23503" && failure.ConstraintName == "extractors_fetcher_id_fkey" {
			return extractor, errors.Join(domain.ErrFetcherNotFound, err)
		}
		if failure.Code == "23503" && failure.ConstraintName == "extractors_symbol_id_fkey" {
			return extractor, errors.Join(domain.ErrSymbolNotFound, err)
		}
	}
	return extractor, err
}

// GetByID includes inactive extractors and returns nil when absent.
func (r Repository) GetByID(ctx context.Context, id int64) (*domain.Extractor, error) {
	return optionalExtractor(r.DB.QueryRow(ctx, getByIDSQL, id))
}

// GetByCode matches an exact case-sensitive code, or returns nil when absent.
func (r Repository) GetByCode(ctx context.Context, code string) (*domain.Extractor, error) {
	return optionalExtractor(r.DB.QueryRow(ctx, getByCodeSQL, code))
}

// Update replaces the complete profile, preserving Code, FetcherID, SymbolID and CreatedAt.
func (r Repository) Update(ctx context.Context, id int64, profile domain.Profile) (*domain.Extractor, error) {
	return optionalExtractor(r.DB.QueryRow(ctx, updateSQL, id, profile.Title, profile.IsActive,
		profile.Format, profile.Fields))
}

// Patch applies validated supplied fields in one UPDATE without a preceding read.
func (r Repository) Patch(ctx context.Context, id int64, changes domain.Changes) (*domain.Extractor, error) {
	return optionalExtractor(r.DB.QueryRow(ctx, patchSQL, id,
		changes.Title.IsSpecified(), patchValue(changes.Title),
		changes.IsActive.IsSpecified(), patchValue(changes.IsActive),
		changes.Format.IsSpecified(), patchValue(changes.Format),
		changes.Fields.IsSpecified(), patchValue(changes.Fields)))
}

// Delete returns the removed definition or nil when absent; its fetcher and symbol are unchanged.
func (r Repository) Delete(ctx context.Context, id int64) (*domain.Extractor, error) {
	return optionalExtractor(r.DB.QueryRow(ctx, deleteSQL, id))
}

func patchValue[T any](field nullable.Nullable[T]) *T {
	if !field.IsSpecified() || field.IsNull() {
		return nil
	}
	value := field.GetOrEmpty()
	return &value
}
