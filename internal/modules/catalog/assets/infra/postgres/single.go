package postgres

import (
	"context"
	_ "embed"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/assets/domain"
)

//go:embed queries/get_by_id.sql
var getByIDSQL string

//go:embed queries/get_by_code.sql
var getByCodeSQL string

//go:embed queries/create.sql
var createSQL string

//go:embed queries/update.sql
var updateSQL string

//go:embed queries/delete.sql
var deleteSQL string

//go:embed queries/patch.sql
var patchSQL string

// GetByID reads one asset, including inactive records, or returns nil when absent.
func (r Repository) GetByID(ctx context.Context, id int64) (*domain.Asset, error) {
	return optionalAsset(r.DB.QueryRow(ctx, getByIDSQL, id))
}

// GetByCode matches the exact case-sensitive code, including inactive assets.
func (r Repository) GetByCode(ctx context.Context, code string) (*domain.Asset, error) {
	return optionalAsset(r.DB.QueryRow(ctx, getByCodeSQL, code))
}

// Create inserts an asset and preserves the native cause of a code conflict.
func (r Repository) Create(ctx context.Context, code string, profile domain.Profile) (domain.Asset, error) {
	asset, err := scanAsset(r.DB.QueryRow(ctx, createSQL, code, profile.Title, profile.IsActive,
		profile.Color, profile.IconURL, profile.Priority, profile.IsHidden))
	var conflict *pgconn.PgError
	if errors.As(err, &conflict) && conflict.Code == "23505" && conflict.ConstraintName == "assets_code_key" {
		return asset, errors.Join(domain.ErrCodeConflict, err)
	}
	return asset, err
}

// Update replaces the complete mutable profile, preserving the code and creation time.
func (r Repository) Update(ctx context.Context, id int64, profile domain.Profile) (*domain.Asset, error) {
	return optionalAsset(r.DB.QueryRow(ctx, updateSQL, id, profile.Title, profile.IsActive,
		profile.Color, profile.IconURL, profile.Priority, profile.IsHidden))
}

// Delete removes an individual asset and returns its previous state, or nil when absent.
func (r Repository) Delete(ctx context.Context, id int64) (*domain.Asset, error) {
	return optionalAsset(r.DB.QueryRow(ctx, deleteSQL, id))
}

// Patch applies validated supplied fields in one statement without reading the old profile.
func (r Repository) Patch(ctx context.Context, id int64, changes domain.Changes) (*domain.Asset, error) {
	return optionalAsset(r.DB.QueryRow(ctx, patchSQL, id,
		changes.Title.IsSpecified(), patchValue(changes.Title),
		changes.IsActive.IsSpecified(), patchValue(changes.IsActive),
		changes.Color.IsSpecified(), patchValue(changes.Color),
		changes.IconURL.IsSpecified(), patchValue(changes.IconURL),
		changes.Priority.IsSpecified(), patchValue(changes.Priority),
		changes.IsHidden.IsSpecified(), patchValue(changes.IsHidden)))
}

func patchValue[T any](field nullable.Nullable[T]) *T {
	if !field.IsSpecified() || field.IsNull() {
		return nil
	}
	value := field.GetOrEmpty()
	return &value
}
