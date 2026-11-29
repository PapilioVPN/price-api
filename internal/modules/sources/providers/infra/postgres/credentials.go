package postgres

import (
	"context"
	_ "embed"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
)

//go:embed queries/credentials/get.sql
var getCredentialsSQL string

//go:embed queries/credentials/get_by_provider_ids.sql
var getCredentialsByProviderIDsSQL string

//go:embed queries/credentials/set.sql
var setCredentialsSQL string

// GetCredentials returns nil for a missing provider, or a record whose Values may be nil.
func (r Repository) GetCredentials(ctx context.Context, providerID int64) (*domain.Credentials, error) {
	return optionalCredentials(r.DB.QueryRow(ctx, getCredentialsSQL, providerID))
}

// SetCredentials replaces the entire map; nil clears it to SQL NULL.
// Missing providers return nil. Login definitions and provider profile fields are untouched.
func (r Repository) SetCredentials(ctx context.Context, providerID int64, values map[string]string) (*domain.Credentials, error) {
	return optionalCredentials(r.DB.QueryRow(ctx, setCredentialsSQL, providerID, values))
}

// GetCredentialsByProviderIDs uses one set query, including providers without credentials.
// Missing/duplicate IDs add no rows; empty input does no I/O. Order is unspecified.
func (r Repository) GetCredentialsByProviderIDs(ctx context.Context, providerIDs []int64) ([]domain.Credentials, error) {
	if len(providerIDs) == 0 {
		return []domain.Credentials{}, nil
	}
	rows, err := r.DB.Query(ctx, getCredentialsByProviderIDsSQL, providerIDs)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Credentials, error) { return scanCredentials(row) })
}

func scanCredentials(row pgx.Row) (domain.Credentials, error) {
	var credentials domain.Credentials
	err := row.Scan(&credentials.ProviderID, &credentials.Values)
	return credentials, err
}

func optionalCredentials(row pgx.Row) (*domain.Credentials, error) {
	credentials, err := scanCredentials(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &credentials, nil
}
