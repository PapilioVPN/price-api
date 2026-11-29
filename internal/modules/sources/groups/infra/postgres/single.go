package postgres

import (
	"context"
	_ "embed"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/sources/groups/domain"
)

//go:embed queries/create.sql
var createSQL string

//go:embed queries/get_by_id.sql
var getByIDSQL string

//go:embed queries/get_by_code.sql
var getByCodeSQL string

//go:embed queries/update.sql
var updateSQL string

//go:embed queries/delete.sql
var deleteSQL string

//go:embed queries/patch.sql
var patchSQL string

// Create inserts a group definition using the caller's pool or transaction.
func (r Repository) Create(ctx context.Context, code string, profile domain.Profile) (domain.Group, error) {
	group, err := scanGroup(r.DB.QueryRow(ctx, createSQL, code, profile.Title, profile.IsActive))
	var conflict *pgconn.PgError
	if errors.As(err, &conflict) && conflict.Code == "23505" && conflict.ConstraintName == "source_groups_code_key" {
		return group, errors.Join(domain.ErrCodeConflict, err)
	}
	return group, err
}

// GetByID reads an individual definition, including inactive ones, or nil if absent.
func (r Repository) GetByID(ctx context.Context, id int64) (*domain.Group, error) {
	return optionalGroup(r.DB.QueryRow(ctx, getByIDSQL, id))
}

// GetByCode matches the exact case-sensitive code, or returns nil if absent.
func (r Repository) GetByCode(ctx context.Context, code string) (*domain.Group, error) {
	return optionalGroup(r.DB.QueryRow(ctx, getByCodeSQL, code))
}

// Update replaces the complete profile, preserving Code and CreatedAt.
func (r Repository) Update(ctx context.Context, id int64, profile domain.Profile) (*domain.Group, error) {
	return optionalGroup(r.DB.QueryRow(ctx, updateSQL, id, profile.Title, profile.IsActive))
}

// Delete returns the removed definition or nil if absent.
func (r Repository) Delete(ctx context.Context, id int64) (*domain.Group, error) {
	group, err := optionalGroup(r.DB.QueryRow(ctx, deleteSQL, id))
	var referenced *pgconn.PgError
	if errors.As(err, &referenced) && referenced.Code == "23001" && referenced.ConstraintName == "providers_group_id_fkey" {
		return nil, errors.Join(domain.ErrInUse, err)
	}
	return group, err
}

// Patch applies validated fields in one UPDATE without reading the existing profile.
func (r Repository) Patch(ctx context.Context, id int64, changes domain.Changes) (*domain.Group, error) {
	return optionalGroup(r.DB.QueryRow(ctx, patchSQL, id,
		changes.Title.IsSpecified(), patchValue(changes.Title),
		changes.IsActive.IsSpecified(), patchValue(changes.IsActive)))
}

func patchValue[T any](field nullable.Nullable[T]) *T {
	if !field.IsSpecified() || field.IsNull() {
		return nil
	}
	value := field.GetOrEmpty()
	return &value
}
