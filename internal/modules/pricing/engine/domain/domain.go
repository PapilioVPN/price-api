// Package domain defines source observations and execution state without I/O or pricing policy.
package domain

import (
	"encoding/json"
	"time"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
)

// Quote is one extractor's latest observation, not a calculated asset price.
// Storage groups quotes by SymbolCode and uses ExtractorCode as the hash field:
// several fetchers of the same provider must not overwrite each other's results.
// An observation replaces the previous state; it must not merge earlier prices
// into a failed attempt. Retention and calculator eligibility are separate policies.
type Quote struct {
	RunID         string
	ProviderID    int64
	SymbolID      int64
	ProviderCode  string
	GroupCode     string
	FetcherCode   string
	ExtractorCode string
	SymbolCode    string
	Currency      symboldomain.Currency
	ObservedAt    time.Time
	Status        ExtractorStatus
	Fields        Fields
	Metadata      Metadata
	Error         *Failure
}

// Fields retains independent results. A nil field means no mapping was configured;
// it is different from a configured missing field, an extraction error and zero.
type Fields struct {
	Price     *FieldResult
	BuyPrice  *FieldResult
	SellPrice *FieldResult
	Fee       *FieldResult
}

// FieldResult preserves the selected value as JSON and its monetary interpretation.
// Raw uses a JSON string for XML text, preserving the original selected text.
// Absent Raw is omitted from stored JSON; explicitly selected null stays present.
// Value, when available, is int64 in Currency's smallest unit, never a float.
// Extraction truncates a fractional part toward zero. It never scales units or
// substitutes another field's value.
type FieldResult struct {
	Value  *int64
	Raw    json.RawMessage `json:",omitempty"`
	Status FieldStatus
	Error  *Failure
}

// FieldStatus distinguishes each configured path's outcome.
type FieldStatus string

const (
	FieldAvailable    FieldStatus = "available"
	FieldError        FieldStatus = "error"
	FieldMarketClosed FieldStatus = "market_closed"
	FieldOmitted      FieldStatus = "omitted"
)

// Metadata retains provider-supplied state without treating absence as false/zero.
// Mapping these values from a response is a separate extractor configuration step.
type Metadata struct {
	ProviderInstrument *string
	QuoteIssue         *string
	BuyEnabled         *bool
	SellEnabled        *bool
	RetryAfterSeconds  *int64
}
