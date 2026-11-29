package postgres

import (
	"context"
	_ "embed"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
)

//go:embed queries/save.sql
var saveSQL string

//go:embed queries/get_by_provider_id.sql
var getByProviderIDSQL string

//go:embed queries/delete.sql
var deleteSQL string

// Save inserts or replaces a provider's complete login configuration in one query.
// Input timestamps are ignored; creation time is preserved on replacement.
// Nil maps/slices become empty JSON collections. Provider credentials are untouched.
func (r Repository) Save(ctx context.Context, login domain.Login) (domain.Login, error) {
	saved, err := scanLogin(r.DB.QueryRow(ctx, saveSQL, login.ProviderID, login.IsActive,
		login.Inputs, login.Steps, login.Outputs, login.AutoLogin))
	var failure *pgconn.PgError
	if errors.As(err, &failure) && failure.Code == "23503" && failure.ConstraintName == "logins_provider_id_fkey" {
		err = errors.Join(domain.ErrProviderNotFound, err)
	}
	return saved, err
}

// GetByProviderID includes inactive definitions and returns nil when absent.
func (r Repository) GetByProviderID(ctx context.Context, providerID int64) (*domain.Login, error) {
	return optionalLogin(r.DB.QueryRow(ctx, getByProviderIDSQL, providerID))
}

// Delete removes only the login definition, returning nil when absent.
func (r Repository) Delete(ctx context.Context, providerID int64) (*domain.Login, error) {
	return optionalLogin(r.DB.QueryRow(ctx, deleteSQL, providerID))
}
