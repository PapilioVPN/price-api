package postgres

import (
	"context"
	_ "embed"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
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

// Create inserts a provider under an existing group.
func (r Repository) Create(ctx context.Context, code string, profile domain.Profile) (domain.Provider, error) {
	provider, err := scanProvider(r.DB.QueryRow(ctx, createSQL, code, profile.GroupID,
		profile.Title, profile.IsActive, profile.WebsiteURL, profile.IconURL, profile.Color))
	return provider, classifyWriteError(err)
}

// GetByID includes inactive providers and returns nil when absent.
func (r Repository) GetByID(ctx context.Context, id int64) (*domain.Provider, error) {
	return optionalProvider(r.DB.QueryRow(ctx, getByIDSQL, id))
}

// GetByCode matches exact, case-sensitive codes and returns nil when absent.
func (r Repository) GetByCode(ctx context.Context, code string) (*domain.Provider, error) {
	return optionalProvider(r.DB.QueryRow(ctx, getByCodeSQL, code))
}

// Update replaces the complete profile; a provider may move to another group.
func (r Repository) Update(ctx context.Context, id int64, profile domain.Profile) (*domain.Provider, error) {
	provider, err := optionalProvider(r.DB.QueryRow(ctx, updateSQL, id, profile.GroupID,
		profile.Title, profile.IsActive, profile.WebsiteURL, profile.IconURL, profile.Color))
	return provider, classifyWriteError(err)
}

// Patch applies validated supplied fields in one UPDATE, without a preceding read.
func (r Repository) Patch(ctx context.Context, id int64, changes domain.Changes) (*domain.Provider, error) {
	provider, err := optionalProvider(r.DB.QueryRow(ctx, patchSQL, id,
		changes.GroupID.IsSpecified(), patchValue(changes.GroupID),
		changes.Title.IsSpecified(), patchValue(changes.Title),
		changes.IsActive.IsSpecified(), patchValue(changes.IsActive),
		changes.WebsiteURL.IsSpecified(), patchValue(changes.WebsiteURL),
		changes.IconURL.IsSpecified(), patchValue(changes.IconURL),
		changes.Color.IsSpecified(), patchValue(changes.Color)))
	return provider, classifyWriteError(err)
}

// Delete returns the removed provider, or nil when absent.
func (r Repository) Delete(ctx context.Context, id int64) (*domain.Provider, error) {
	return optionalProvider(r.DB.QueryRow(ctx, deleteSQL, id))
}

func classifyWriteError(err error) error {
	var failure *pgconn.PgError
	if errors.As(err, &failure) {
		if failure.Code == "23505" && failure.ConstraintName == "providers_code_key" {
			return errors.Join(domain.ErrCodeConflict, err)
		}
		if failure.Code == "23503" && failure.ConstraintName == "providers_group_id_fkey" {
			return errors.Join(domain.ErrGroupNotFound, err)
		}
	}
	return err
}

func patchValue[T any](field nullable.Nullable[T]) *T {
	if !field.IsSpecified() || field.IsNull() {
		return nil
	}
	value := field.GetOrEmpty()
	return &value
}
