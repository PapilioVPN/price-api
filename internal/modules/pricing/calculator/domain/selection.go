// Package domain declares calculator inputs and results independently of storage.
package domain

import (
	"time"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	conversiondomain "github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	"github.com/PapilioVPN/price-api/internal/shared/money"
)

// SelectionPolicy scopes aggregation to one symbol in a declared currency/unit.
// All inputs must use that same unit; normalization belongs to conversions.
// Settling the final asset price remains a separate calculation.
type SelectionPolicy struct {
	SymbolCode      string
	Currency        symboldomain.Currency
	Aggregation     settingsdomain.Aggregation
	GroupPriorities []settingsdomain.GroupPriority
}

// Selection retains every supplied observation and why it did or did not vote.
// GroupCode is empty when no configured group has a usable quote. Amounts are
// symbol amounts, not final asset prices and must not enter assets:price directly.
type Selection struct {
	SymbolCode  string
	Currency    symboldomain.Currency
	Aggregation settingsdomain.Aggregation
	GroupCode   string
	Amounts     money.Amounts
	ObservedAt  time.Time
	Decisions   []QuoteDecision
}

type QuoteDecision struct {
	Quote            enginedomain.Quote
	Reason           SelectionReason
	Conversion       *conversiondomain.ConvertedAmounts
	ConversionPolicy *conversiondomain.Conversion
	Error            *Failure
}

// AssetPolicy selects already normalized observations across an asset's symbols.
type AssetPolicy struct {
	AssetCode       string
	Currency        symboldomain.Currency
	Aggregation     settingsdomain.Aggregation
	GroupPriorities []settingsdomain.GroupPriority
}

type AssetSelection struct {
	AssetCode   string
	Currency    symboldomain.Currency
	Aggregation settingsdomain.Aggregation
	GroupCode   string
	Amounts     money.Amounts
	ObservedAt  time.Time
	Decisions   []QuoteDecision
}

type SelectionReason string

const (
	ReasonSelected              SelectionReason = "selected"
	ReasonSuperseded            SelectionReason = "superseded"
	ReasonUnavailable           SelectionReason = "unavailable"
	ReasonMarketClosed          SelectionReason = "market_closed"
	ReasonGroupNotSelected      SelectionReason = "group_not_selected"
	ReasonGroupNotReached       SelectionReason = "group_not_reached"
	ReasonSymbolMismatch        SelectionReason = "symbol_mismatch"
	ReasonCurrencyMismatch      SelectionReason = "currency_mismatch"
	ReasonConfigurationMismatch SelectionReason = "configuration_mismatch"
	ReasonConversionUnavailable SelectionReason = "conversion_unavailable"
)
