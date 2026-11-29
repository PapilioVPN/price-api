package postgres

import (
	"context"
	_ "embed"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
)

// Configurations reads materialized execution inputs without modifying definitions.
type Configurations struct{ DB DB }

//go:embed queries/execution/get_by_code.sql
var executionByCodeSQL string

//go:embed queries/execution/get_by_codes.sql
var executionByCodesSQL string

//go:embed queries/execution/get_by_source_code.sql
var executionBySourceSQL string

//go:embed queries/execution/get_by_source_codes.sql
var executionBySourcesSQL string

//go:embed queries/execution/get_active.sql
var executionActiveSQL string

func scanExecution(row pgx.Row) (domain.ExecutionConfiguration, error) {
	var v domain.ExecutionConfiguration
	d := &v.Configuration
	err := row.Scan(&v.AssetID, &d.AssetCode, &d.SourceAssetCode, &d.Multiplier, &d.Divisor, &d.RoundingIncrement, &d.CreatedAt, &d.UpdatedAt)
	return v, err
}
func (r Configurations) GetByCode(ctx context.Context, code string) (*domain.ExecutionConfiguration, error) {
	v, err := scanExecution(r.DB.QueryRow(ctx, executionByCodeSQL, code))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}
func collectExecution(rows pgx.Rows) ([]domain.ExecutionConfiguration, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.ExecutionConfiguration, error) { return scanExecution(row) })
}
func (r Configurations) GetByCodes(ctx context.Context, codes []string) ([]domain.ExecutionConfiguration, error) {
	if len(codes) == 0 {
		return []domain.ExecutionConfiguration{}, nil
	}
	rows, err := r.DB.Query(ctx, executionByCodesSQL, codes)
	if err != nil {
		return nil, err
	}
	return collectExecution(rows)
}

// One source owns an aggregate of destinations; this is a scalar source lookup.
func (r Configurations) GetBySourceCode(ctx context.Context, code string) ([]domain.ExecutionConfiguration, error) {
	rows, err := r.DB.Query(ctx, executionBySourceSQL, code)
	if err != nil {
		return nil, err
	}
	return collectExecution(rows)
}
func (r Configurations) GetBySourceCodes(ctx context.Context, codes []string) ([]domain.ExecutionConfiguration, error) {
	if len(codes) == 0 {
		return []domain.ExecutionConfiguration{}, nil
	}
	rows, err := r.DB.Query(ctx, executionBySourcesSQL, codes)
	if err != nil {
		return nil, err
	}
	return collectExecution(rows)
}
func (r Configurations) GetActive(ctx context.Context) ([]domain.ExecutionConfiguration, error) {
	rows, err := r.DB.Query(ctx, executionActiveSQL)
	if err != nil {
		return nil, err
	}
	return collectExecution(rows)
}
