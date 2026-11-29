package postgres

import (
	"context"
	_ "embed"

	"github.com/jackc/pgx/v5"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
)

//go:embed queries/configurations/get_by_codes.sql
var configurationsByCodesSQL string

//go:embed queries/configurations/get_active.sql
var activeConfigurationsSQL string

//go:embed queries/configurations/symbols_by_codes.sql
var referenceSymbolsByCodesSQL string

func (r Configurations) GetByCodes(ctx context.Context, codes []string) ([]domain.ExecutionConfiguration, error) {
	if len(codes) == 0 {
		return []domain.ExecutionConfiguration{}, nil
	}
	rows, err := r.DB.Query(ctx, configurationsByCodesSQL, codes)
	if err != nil {
		return nil, err
	}
	return r.collect(ctx, rows)
}

// GetActive returns the complete eligible set, without a page cutoff or schedule dependency.
func (r Configurations) GetActive(ctx context.Context) ([]domain.ExecutionConfiguration, error) {
	rows, err := r.DB.Query(ctx, activeConfigurationsSQL)
	if err != nil {
		return nil, err
	}
	return r.collect(ctx, rows)
}

func (r Configurations) collect(ctx context.Context, rows pgx.Rows) ([]domain.ExecutionConfiguration, error) {
	values, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.ExecutionConfiguration, error) {
		return scanConfiguration(row)
	})
	if err != nil || len(values) == 0 {
		return values, err
	}
	codes := make([]string, len(values))
	for i, value := range values {
		codes[i] = value.Settings.BubbleCode
	}
	rows, err = r.DB.Query(ctx, referenceSymbolsByCodesSQL, codes)
	if err != nil {
		return nil, err
	}
	symbols, err := pgx.CollectRows(rows, scanReference)
	if err != nil {
		return nil, err
	}
	attachReferences(values, symbols)
	return values, nil
}
