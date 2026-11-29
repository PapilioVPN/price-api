package postgres

import (
	"context"
	_ "embed"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
)

//go:embed queries/save.sql
var saveSQL string

//go:embed queries/get_by_symbol_id.sql
var getBySymbolIDSQL string

//go:embed queries/delete.sql
var deleteSQL string

//go:embed queries/get_symbol.sql
var getSymbolSQL string

//go:embed queries/exchange_rate_exists.sql
var exchangeRateExistsSQL string

// Save replaces all conversion fields in one query and returns current catalog
// context. It preserves creation time and ignores supplied context/timestamps.
func (r Repository) Save(ctx context.Context, input domain.Conversion) (domain.Conversion, error) {
	saved, err := scanConversion(r.DB.QueryRow(ctx, saveSQL, input.SymbolID, input.ToCurrency,
		input.Multiplier, input.Divisor, input.ExchangeRateCode, input.RoundingIncrement))
	var native *pgconn.PgError
	if errors.As(err, &native) && native.Code == "23503" && native.ConstraintName == "symbol_conversions_symbol_id_fkey" {
		err = errors.Join(domain.ErrSymbolNotFound, err)
	}
	return saved, err
}

func (r Repository) GetBySymbolID(ctx context.Context, symbolID int64) (*domain.Conversion, error) {
	return optionalConversion(r.DB.QueryRow(ctx, getBySymbolIDSQL, symbolID))
}

// Delete removes only the conversion, preserving its symbol and parent asset.
func (r Repository) Delete(ctx context.Context, symbolID int64) (*domain.Conversion, error) {
	return optionalConversion(r.DB.QueryRow(ctx, deleteSQL, symbolID))
}

// GetSymbol materializes only the catalog context required for validation.
func (r Repository) GetSymbol(ctx context.Context, symbolID int64) (*domain.ConversionSymbol, error) {
	var symbol domain.ConversionSymbol
	err := r.DB.QueryRow(ctx, getSymbolSQL, symbolID).Scan(&symbol.ID, &symbol.Code, &symbol.AssetCode, &symbol.Currency)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &symbol, nil
}

func (r Repository) ExchangeRateExists(ctx context.Context, code string) (bool, error) {
	var exists bool
	err := r.DB.QueryRow(ctx, exchangeRateExistsSQL, code).Scan(&exists)
	return exists, err
}
