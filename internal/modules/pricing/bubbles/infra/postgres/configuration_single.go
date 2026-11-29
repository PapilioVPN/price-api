package postgres

import (
	"context"
	_ "embed"
	"errors"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	"github.com/jackc/pgx/v5"
)

//go:embed queries/configurations/get_by_code.sql
var configurationByCodeSQL string

//go:embed queries/configurations/symbols_by_code.sql
var referenceSymbolsByCodeSQL string

// GetByCode is a scalar aggregate read, independent of the set path.
func (r Configurations) GetByCode(ctx context.Context, code string) (*domain.ExecutionConfiguration, error) {
	value, err := scanConfiguration(r.DB.QueryRow(ctx, configurationByCodeSQL, code))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := r.DB.Query(ctx, referenceSymbolsByCodeSQL, code)
	if err != nil {
		return nil, err
	}
	symbols, err := pgx.CollectRows(rows, scanReference)
	if err != nil {
		return nil, err
	}
	values := []domain.ExecutionConfiguration{value}
	attachReferences(values, symbols)
	return &values[0], nil
}
