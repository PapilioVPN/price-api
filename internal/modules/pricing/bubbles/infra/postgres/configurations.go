package postgres

import (
	"time"

	"github.com/jackc/pgx/v5"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	calculatordomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	conversiondomain "github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
)

// Configurations projects active bubble/asset definitions and selected symbols.
// It borrows the pool and closes every row set before returning an aggregate.
type Configurations struct{ DB DB }

func scanConfiguration(row pgx.Row) (domain.ExecutionConfiguration, error) {
	var value domain.ExecutionConfiguration
	s := &value.Settings
	err := row.Scan(&s.BubbleCode, &s.SymbolCodes, &s.Aggregation, &s.GroupPriorities,
		&s.CreatedAt, &s.UpdatedAt, &value.Reference.AssetID)
	value.Reference.AssetCode = s.BubbleCode
	value.Reference.Symbols = []calculatordomain.SymbolConfiguration{}
	return value, err
}

type referenceRow struct {
	code      string
	symbolID  int64
	symbol    calculatordomain.SymbolConfiguration
	extractor *calculatordomain.ExtractorIdentity
}

func scanReference(row pgx.CollectableRow) (referenceRow, error) {
	var value referenceRow
	var to *symboldomain.Currency
	var multiplier, divisor, rate *string
	var increment *int64
	var created, updated *time.Time
	var extractor, fetcher, provider, group *string
	err := row.Scan(&value.code, &value.symbolID, &value.symbol.Code, &value.symbol.Currency,
		&to, &multiplier, &divisor, &rate, &increment, &created, &updated,
		&extractor, &fetcher, &provider, &group)
	if err != nil {
		return value, err
	}
	value.symbol.Extractors = []calculatordomain.ExtractorIdentity{}
	if to != nil {
		value.symbol.Conversion = &conversiondomain.Conversion{SymbolID: value.symbolID,
			SymbolCode: value.symbol.Code, AssetCode: value.code, FromCurrency: value.symbol.Currency,
			ToCurrency: *to, Multiplier: *multiplier, Divisor: *divisor,
			ExchangeRateCode: *rate, RoundingIncrement: *increment, CreatedAt: *created, UpdatedAt: *updated}
	}
	if extractor != nil {
		value.extractor = &calculatordomain.ExtractorIdentity{ExtractorCode: *extractor,
			FetcherCode: *fetcher, ProviderCode: *provider, GroupCode: *group}
	}
	return value, nil
}

func attachReferences(values []domain.ExecutionConfiguration, rows []referenceRow) {
	positions := make(map[string]int, len(values))
	for i, value := range values {
		positions[value.Settings.BubbleCode] = i
	}
	symbols := make(map[int64]int)
	for _, row := range rows {
		i, found := positions[row.code]
		if !found {
			continue
		}
		j, found := symbols[row.symbolID]
		if !found {
			j = len(values[i].Reference.Symbols)
			symbols[row.symbolID] = j
			values[i].Reference.Symbols = append(values[i].Reference.Symbols, row.symbol)
		}
		if row.extractor != nil {
			values[i].Reference.Symbols[j].Extractors = append(values[i].Reference.Symbols[j].Extractors, *row.extractor)
		}
	}
}
