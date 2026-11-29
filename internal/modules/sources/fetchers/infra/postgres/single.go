package postgres

import (
	"context"
	_ "embed"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/sources/fetchers/domain"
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

// Create stores one request definition under an existing provider without rendering it.
func (r Repository) Create(ctx context.Context, providerID int64, code string, profile domain.Profile) (domain.Fetcher, error) {
	fetcher, err := scanFetcher(r.DB.QueryRow(ctx, createSQL, providerID, code,
		profile.Title, profile.IsActive, profile.Request, int64(profile.PollInterval)))
	var failure *pgconn.PgError
	if errors.As(err, &failure) {
		if failure.Code == "23505" && failure.ConstraintName == "fetchers_code_key" {
			return fetcher, errors.Join(domain.ErrCodeConflict, err)
		}
		if failure.Code == "23503" && failure.ConstraintName == "fetchers_provider_id_fkey" {
			return fetcher, errors.Join(domain.ErrProviderNotFound, err)
		}
	}
	return fetcher, err
}

// GetByID includes inactive fetchers and returns nil when absent.
func (r Repository) GetByID(ctx context.Context, id int64) (*domain.Fetcher, error) {
	return optionalFetcher(r.DB.QueryRow(ctx, getByIDSQL, id))
}

// GetByCode matches an exact case-sensitive code, or returns nil when absent.
func (r Repository) GetByCode(ctx context.Context, code string) (*domain.Fetcher, error) {
	return optionalFetcher(r.DB.QueryRow(ctx, getByCodeSQL, code))
}

// Update replaces the complete profile, preserving Code, ProviderID and CreatedAt.
func (r Repository) Update(ctx context.Context, id int64, profile domain.Profile) (*domain.Fetcher, error) {
	return optionalFetcher(r.DB.QueryRow(ctx, updateSQL, id, profile.Title, profile.IsActive,
		profile.Request, int64(profile.PollInterval)))
}

// Patch applies validated supplied fields in one UPDATE without a preceding read.
func (r Repository) Patch(ctx context.Context, id int64, changes domain.Changes) (*domain.Fetcher, error) {
	return optionalFetcher(r.DB.QueryRow(ctx, patchSQL, id,
		changes.Title.IsSpecified(), patchValue(changes.Title),
		changes.IsActive.IsSpecified(), patchValue(changes.IsActive),
		changes.Request.IsSpecified(), patchValue(changes.Request),
		changes.PollInterval.IsSpecified(), patchValue(changes.PollInterval)))
}

// Delete returns the removed definition or nil when absent; its provider is unchanged.
func (r Repository) Delete(ctx context.Context, id int64) (*domain.Fetcher, error) {
	return optionalFetcher(r.DB.QueryRow(ctx, deleteSQL, id))
}

func patchValue[T any](field nullable.Nullable[T]) *T {
	if !field.IsSpecified() || field.IsNull() {
		return nil
	}
	value := field.GetOrEmpty()
	return &value
}
