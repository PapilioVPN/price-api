package postgres

import (
	"context"
	_ "embed"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/oapi-codegen/nullable"

	"github.com/PapilioVPN/price-api/internal/modules/catalog/bubbles/domain"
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

// Create inserts a bubble definition without requiring a corresponding asset.
func (r Repository) Create(ctx context.Context, code string, profile domain.Profile) (domain.Bubble, error) {
	bubble, err := scanBubble(r.DB.QueryRow(ctx, createSQL, code, profile.Title, profile.IsActive,
		profile.Color, profile.IconURL, profile.Priority))
	var conflict *pgconn.PgError
	if errors.As(err, &conflict) && conflict.Code == "23505" && conflict.ConstraintName == "bubbles_code_key" {
		return bubble, errors.Join(domain.ErrCodeConflict, err)
	}
	return bubble, err
}

// GetByID reads an individual definition, including inactive ones, or nil if absent.
func (r Repository) GetByID(ctx context.Context, id int64) (*domain.Bubble, error) {
	return optionalBubble(r.DB.QueryRow(ctx, getByIDSQL, id))
}

// GetByCode matches the exact case-sensitive code, or returns nil if absent.
func (r Repository) GetByCode(ctx context.Context, code string) (*domain.Bubble, error) {
	return optionalBubble(r.DB.QueryRow(ctx, getByCodeSQL, code))
}

// Update replaces the complete profile, preserving Code and CreatedAt.
func (r Repository) Update(ctx context.Context, id int64, profile domain.Profile) (*domain.Bubble, error) {
	return optionalBubble(r.DB.QueryRow(ctx, updateSQL, id, profile.Title, profile.IsActive,
		profile.Color, profile.IconURL, profile.Priority))
}

// Delete returns the removed definition or nil if absent. Assets are unaffected.
func (r Repository) Delete(ctx context.Context, id int64) (*domain.Bubble, error) {
	return optionalBubble(r.DB.QueryRow(ctx, deleteSQL, id))
}

// Patch applies validated fields in one UPDATE without reading the existing profile.
func (r Repository) Patch(ctx context.Context, id int64, changes domain.Changes) (*domain.Bubble, error) {
	return optionalBubble(r.DB.QueryRow(ctx, patchSQL, id,
		changes.Title.IsSpecified(), patchValue(changes.Title),
		changes.IsActive.IsSpecified(), patchValue(changes.IsActive),
		changes.Color.IsSpecified(), patchValue(changes.Color),
		changes.IconURL.IsSpecified(), patchValue(changes.IconURL),
		changes.Priority.IsSpecified(), patchValue(changes.Priority)))
}

func patchValue[T any](field nullable.Nullable[T]) *T {
	if !field.IsSpecified() || field.IsNull() {
		return nil
	}
	value := field.GetOrEmpty()
	return &value
}
