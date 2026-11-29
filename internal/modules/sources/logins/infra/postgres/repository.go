// Package postgres owns native PostgreSQL reads and writes for login definitions.
package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
)

// DB is implemented by pgxpool.Pool and pgx.Tx.
type DB interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Repository borrows the caller's pool or transaction and never commits it.
type Repository struct{ DB DB }

func scanLogin(row pgx.Row) (domain.Login, error) {
	var login domain.Login
	err := row.Scan(&login.ProviderID, &login.IsActive, &login.Inputs, &login.Steps,
		&login.Outputs, &login.AutoLogin, &login.CreatedAt, &login.UpdatedAt)
	return login, err
}

func optionalLogin(row pgx.Row) (*domain.Login, error) {
	login, err := scanLogin(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &login, nil
}
