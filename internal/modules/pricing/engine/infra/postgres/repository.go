// Package postgres reads the engine's execution configuration across source and
// catalog definitions. It does not own or mutate those definitions.
package postgres

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

// DB is the native query protocol implemented by pgxpool.Pool and pgx.Tx.
type DB interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Repository borrows its caller's pool or transaction and returns materialized data.
// No connection or cursor escapes a read. The caller owns transaction completion.
type Repository struct{ DB DB }

func scanFetcher(row pgx.Row) (domain.FetcherConfiguration, error) {
	var configuration domain.FetcherConfiguration
	err := row.Scan(&configuration.ID, &configuration.ProviderID, &configuration.Code,
		&configuration.Request, &configuration.UpdatedAt, &configuration.ProviderCode,
		&configuration.GroupCode, &configuration.Credentials, &configuration.AutoLogin, &configuration.LoginUpdatedAt)
	configuration.Extractors = []domain.ExtractorConfiguration{}
	return configuration, err
}

func scanExtractor(row pgx.CollectableRow) (domain.ExtractorConfiguration, error) {
	var configuration domain.ExtractorConfiguration
	err := row.Scan(&configuration.ID, &configuration.FetcherID, &configuration.Code,
		&configuration.Format, &configuration.Fields, &configuration.UpdatedAt,
		&configuration.SymbolID, &configuration.SymbolCode, &configuration.Currency)
	return configuration, err
}
