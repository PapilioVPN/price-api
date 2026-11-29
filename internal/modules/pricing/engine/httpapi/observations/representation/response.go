// Package representation defines the explicit JSON contract for cached engine results.
package representation

import (
	"encoding/json"
	"time"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	domain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

type Failure struct {
	Kind            domain.FailureKind `json:"kind"`
	Message         string             `json:"message"`
	HTTPStatusCode  *int               `json:"http_status_code"`
	Path            string             `json:"path"`
	ResponseContent string             `json:"response_content"`
}

type FieldResult struct {
	Value  *int64             `json:"value"`
	Raw    json.RawMessage    `json:"raw,omitempty"`
	Status domain.FieldStatus `json:"status"`
	Error  *Failure           `json:"error"`
}

type Fields struct {
	Price     *FieldResult `json:"price"`
	BuyPrice  *FieldResult `json:"buy_price"`
	SellPrice *FieldResult `json:"sell_price"`
	Fee       *FieldResult `json:"fee"`
}

type Metadata struct {
	ProviderInstrument *string `json:"provider_instrument"`
	QuoteIssue         *string `json:"quote_issue"`
	BuyEnabled         *bool   `json:"buy_enabled"`
	SellEnabled        *bool   `json:"sell_enabled"`
	RetryAfterSeconds  *int64  `json:"retry_after_seconds"`
}

type Quote struct {
	RunID         string                 `json:"run_id"`
	ProviderCode  string                 `json:"provider_code"`
	GroupCode     string                 `json:"group_code"`
	FetcherCode   string                 `json:"fetcher_code"`
	ExtractorCode string                 `json:"extractor_code"`
	SymbolCode    string                 `json:"symbol_code"`
	Currency      symboldomain.Currency  `json:"currency"`
	ObservedAt    time.Time              `json:"observed_at"`
	Status        domain.ExtractorStatus `json:"status"`
	Fields        Fields                 `json:"fields"`
	Metadata      Metadata               `json:"metadata"`
	Error         *Failure               `json:"error"`
}

type FetcherRun struct {
	RunID          string               `json:"run_id"`
	ProviderCode   string               `json:"provider_code"`
	FetcherCode    string               `json:"fetcher_code"`
	StartedAt      time.Time            `json:"started_at"`
	FinishedAt     time.Time            `json:"finished_at"`
	Status         domain.FetcherStatus `json:"status"`
	HTTPStatusCode *int                 `json:"http_status_code"`
	Error          *Failure             `json:"error"`
}

type ExtractorRun struct {
	RunID         string                 `json:"run_id"`
	FetcherCode   string                 `json:"fetcher_code"`
	ExtractorCode string                 `json:"extractor_code"`
	SymbolCode    string                 `json:"symbol_code"`
	StartedAt     time.Time              `json:"started_at"`
	FinishedAt    time.Time              `json:"finished_at"`
	Status        domain.ExtractorStatus `json:"status"`
	Error         *Failure               `json:"error"`
}

type Statistics struct {
	Runs              int64      `json:"runs"`
	Errors            int64      `json:"errors"`
	ConsecutiveErrors int64      `json:"consecutive_errors"`
	LastSuccessAt     *time.Time `json:"last_success_at"`
	LastErrorAt       *time.Time `json:"last_error_at"`
	LastError         *Failure   `json:"last_error"`
}

type FieldFailures struct {
	Price     *Failure `json:"price"`
	BuyPrice  *Failure `json:"buy_price"`
	SellPrice *Failure `json:"sell_price"`
	Fee       *Failure `json:"fee"`
}

type FetcherState struct {
	Latest     FetcherRun `json:"latest"`
	Statistics Statistics `json:"statistics"`
}

type ExtractorState struct {
	Latest          ExtractorRun  `json:"latest"`
	Statistics      Statistics    `json:"statistics"`
	LastFieldErrors FieldFailures `json:"last_field_errors"`
}

func FailureOf(value *domain.Failure) *Failure {
	if value == nil {
		return nil
	}
	return &Failure{Kind: value.Kind, Message: value.Message, HTTPStatusCode: value.HTTPStatusCode, Path: value.Path, ResponseContent: value.ResponseContent}
}

func FieldResultOf(value *domain.FieldResult) *FieldResult {
	if value == nil {
		return nil
	}
	return &FieldResult{Value: value.Value, Raw: value.Raw, Status: value.Status, Error: FailureOf(value.Error)}
}

func FieldsOf(value domain.Fields) Fields {
	return Fields{Price: FieldResultOf(value.Price), BuyPrice: FieldResultOf(value.BuyPrice), SellPrice: FieldResultOf(value.SellPrice), Fee: FieldResultOf(value.Fee)}
}

func MetadataOf(value domain.Metadata) Metadata {
	return Metadata{ProviderInstrument: value.ProviderInstrument, QuoteIssue: value.QuoteIssue, BuyEnabled: value.BuyEnabled, SellEnabled: value.SellEnabled, RetryAfterSeconds: value.RetryAfterSeconds}
}

func QuoteOf(value domain.Quote) Quote {
	return Quote{RunID: value.RunID, ProviderCode: value.ProviderCode, GroupCode: value.GroupCode, FetcherCode: value.FetcherCode, ExtractorCode: value.ExtractorCode, SymbolCode: value.SymbolCode, Currency: value.Currency, ObservedAt: value.ObservedAt, Status: value.Status, Fields: FieldsOf(value.Fields), Metadata: MetadataOf(value.Metadata), Error: FailureOf(value.Error)}
}

func FetcherRunOf(value domain.FetcherRun) FetcherRun {
	return FetcherRun{RunID: value.RunID, ProviderCode: value.ProviderCode, FetcherCode: value.FetcherCode, StartedAt: value.StartedAt, FinishedAt: value.FinishedAt, Status: value.Status, HTTPStatusCode: value.HTTPStatusCode, Error: FailureOf(value.Error)}
}

func ExtractorRunOf(value domain.ExtractorRun) ExtractorRun {
	return ExtractorRun{RunID: value.RunID, FetcherCode: value.FetcherCode, ExtractorCode: value.ExtractorCode, SymbolCode: value.SymbolCode, StartedAt: value.StartedAt, FinishedAt: value.FinishedAt, Status: value.Status, Error: FailureOf(value.Error)}
}

func StatisticsOf(value domain.Statistics) Statistics {
	return Statistics{Runs: value.Runs, Errors: value.Errors, ConsecutiveErrors: value.ConsecutiveErrors, LastSuccessAt: value.LastSuccessAt, LastErrorAt: value.LastErrorAt, LastError: FailureOf(value.LastError)}
}

func FieldFailuresOf(value domain.FieldFailures) FieldFailures {
	return FieldFailures{Price: FailureOf(value.Price), BuyPrice: FailureOf(value.BuyPrice), SellPrice: FailureOf(value.SellPrice), Fee: FailureOf(value.Fee)}
}

func FetcherStateOf(value domain.FetcherState) FetcherState {
	return FetcherState{Latest: FetcherRunOf(value.Latest), Statistics: StatisticsOf(value.Statistics)}
}

func ExtractorStateOf(value domain.ExtractorState) ExtractorState {
	return ExtractorState{Latest: ExtractorRunOf(value.Latest), Statistics: StatisticsOf(value.Statistics), LastFieldErrors: FieldFailuresOf(value.LastFieldErrors)}
}
