// Package postgres projects only the configuration needed to price catalog assets.
package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	conversiondomain "github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
)

type DB interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

// Repository borrows the pool; all rows close before the next pipeline phase.
type Repository struct{ DB DB }

func scanAsset(row pgx.Row) (domain.Configuration, error) {
	var value domain.Configuration
	err := row.Scan(&value.AssetID, &value.AssetCode, &value.ScheduleEnabled, &value.Aggregation, &value.GroupPriorities)
	value.Symbols = []domain.SymbolConfiguration{}
	return value, err
}

type symbolRow struct {
	assetID, symbolID int64
	symbol            domain.SymbolConfiguration
	extractor         *domain.ExtractorIdentity
}

func scanSymbol(row pgx.CollectableRow) (symbolRow, error) {
	var value symbolRow
	var to *symboldomain.Currency
	var multiplier, divisor, rate *string
	var increment *int64
	var created, updated *time.Time
	var extractor, fetcher, provider, group *string
	err := row.Scan(&value.assetID, &value.symbolID, &value.symbol.Code, &value.symbol.Currency,
		&to, &multiplier, &divisor, &rate, &increment, &created, &updated,
		&extractor, &fetcher, &provider, &group)
	if err != nil {
		return value, err
	}
	value.symbol.Extractors = []domain.ExtractorIdentity{}
	if to != nil {
		value.symbol.Conversion = &conversiondomain.Conversion{SymbolID: value.symbolID,
			SymbolCode: value.symbol.Code, FromCurrency: value.symbol.Currency, ToCurrency: *to,
			Multiplier: *multiplier, Divisor: *divisor, ExchangeRateCode: *rate, RoundingIncrement: *increment,
			CreatedAt: *created, UpdatedAt: *updated}
	}
	if extractor != nil {
		value.extractor = &domain.ExtractorIdentity{ExtractorCode: *extractor, FetcherCode: *fetcher, ProviderCode: *provider, GroupCode: *group}
	}
	return value, nil
}

// attach groups a native child-set read in memory, without per-asset queries.
func attach(configurations []domain.Configuration, symbols []symbolRow) {
	assets := make(map[int64]int, len(configurations))
	for i, cfg := range configurations {
		assets[cfg.AssetID] = i
	}
	positions := make(map[int64]int)
	for _, row := range symbols {
		i, found := assets[row.assetID]
		if !found {
			continue
		}
		j, found := positions[row.symbolID]
		if !found {
			j = len(configurations[i].Symbols)
			positions[row.symbolID] = j
			if row.symbol.Conversion != nil {
				row.symbol.Conversion.AssetCode = configurations[i].AssetCode
			}
			configurations[i].Symbols = append(configurations[i].Symbols, row.symbol)
		}
		if row.extractor != nil {
			configurations[i].Symbols[j].Extractors = append(configurations[i].Symbols[j].Extractors, *row.extractor)
		}
	}
}
