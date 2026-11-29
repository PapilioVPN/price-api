package postgres

import (
	"context"
	_ "embed"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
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

// Create inserts a symbol under an existing asset and preserves native storage errors.
func (r Repository) Create(ctx context.Context, assetID int64, code string, profile domain.Profile) (domain.Symbol, error) {
	symbol, err := scanSymbol(r.DB.QueryRow(ctx, createSQL, assetID, code, profile.Title, profile.Currency,
		profile.IsActive, profile.Description, profile.Color, profile.IconURL, profile.Priority))
	var failure *pgconn.PgError
	if errors.As(err, &failure) && failure.Code == "23505" && failure.ConstraintName == "symbols_code_key" {
		return symbol, errors.Join(domain.ErrCodeConflict, err)
	}
	if errors.As(err, &failure) && failure.Code == "23503" && failure.ConstraintName == "symbols_asset_id_fkey" {
		return symbol, errors.Join(domain.ErrAssetNotFound, err)
	}
	return symbol, err
}

// GetByID includes inactive symbols and returns nil when absent.
func (r Repository) GetByID(ctx context.Context, id int64) (*domain.Symbol, error) {
	return optionalSymbol(r.DB.QueryRow(ctx, getByIDSQL, id))
}

// GetByCode matches an exact case-sensitive code, or returns nil when absent.
func (r Repository) GetByCode(ctx context.Context, code string) (*domain.Symbol, error) {
	return optionalSymbol(r.DB.QueryRow(ctx, getByCodeSQL, code))
}

// Update replaces the complete profile, preserving Code, AssetID and CreatedAt.
func (r Repository) Update(ctx context.Context, id int64, profile domain.Profile) (*domain.Symbol, error) {
	return optionalSymbol(r.DB.QueryRow(ctx, updateSQL, id, profile.Title, profile.Currency,
		profile.IsActive, profile.Description, profile.Color, profile.IconURL, profile.Priority))
}

// Patch applies validated supplied fields in one UPDATE without a preceding read.
func (r Repository) Patch(ctx context.Context, id int64, changes domain.Changes) (*domain.Symbol, error) {
	return optionalSymbol(r.DB.QueryRow(ctx, patchSQL, id,
		changes.Title.IsSpecified(), patchValue(changes.Title),
		changes.Currency.IsSpecified(), patchValue(changes.Currency),
		changes.IsActive.IsSpecified(), patchValue(changes.IsActive),
		changes.Description.IsSpecified(), patchValue(changes.Description),
		changes.Color.IsSpecified(), patchValue(changes.Color),
		changes.IconURL.IsSpecified(), patchValue(changes.IconURL),
		changes.Priority.IsSpecified(), patchValue(changes.Priority)))
}

// Delete returns the removed symbol or nil when absent; its asset is unaffected.
func (r Repository) Delete(ctx context.Context, id int64) (*domain.Symbol, error) {
	return optionalSymbol(r.DB.QueryRow(ctx, deleteSQL, id))
}

func patchValue[T any](field nullable.Nullable[T]) *T {
	if !field.IsSpecified() || field.IsNull() {
		return nil
	}
	value := field.GetOrEmpty()
	return &value
}
