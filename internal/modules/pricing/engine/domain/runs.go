package domain

import "time"

// Run identifies accepted asynchronous work, not a completed fetch attempt.
type Run struct {
	ID    string
	Queue string
}

// FetcherRun records one fetch attempt independently of its extractors' outcomes.
// Configuration failures can prevent HTTP; HTTPStatusCode is nil in that case.
// A successful HTTP fetch can still produce failed or partially successful extractors.
type FetcherRun struct {
	RunID          string
	ProviderCode   string
	FetcherCode    string
	StartedAt      time.Time
	FinishedAt     time.Time
	Status         FetcherStatus
	HTTPStatusCode *int
	Error          *Failure
}

type FetcherStatus string

const (
	FetcherSuccess FetcherStatus = "success"
	FetcherError   FetcherStatus = "error"
)

// ExtractorRun records one mapping's outcome. FetchFailed means extraction did not
// run because the parent request failed, and must not count as an extraction error.
// Error identifies a document/mapping failure; field failures stay with Quote.Fields.
type ExtractorRun struct {
	RunID         string
	FetcherCode   string
	ExtractorCode string
	SymbolCode    string
	StartedAt     time.Time
	FinishedAt    time.Time
	Status        ExtractorStatus
	Error         *Failure
}

type ExtractorStatus string

const (
	ExtractorSuccess      ExtractorStatus = "success"
	ExtractorPartial      ExtractorStatus = "partial"
	ExtractorError        ExtractorStatus = "error"
	ExtractorMarketClosed ExtractorStatus = "market_closed"
	ExtractorFetchFailed  ExtractorStatus = "fetch_failed"
)

// Statistics summarizes actual executions, not historical prices or run records.
// A partial extractor failure counts once, irrespective of the number of bad fields.
// Market closure and fetch-failed skipped extraction do not count as extractor errors.
// LastError and LastErrorAt survive recovery; a successful latest run has no Error.
type Statistics struct {
	Runs              int64
	Errors            int64
	ConsecutiveErrors int64
	LastSuccessAt     *time.Time
	LastErrorAt       *time.Time
	LastError         *Failure
}

// FetcherState retains the latest attempt and cumulative fetcher statistics.
type FetcherState struct {
	Latest     FetcherRun
	Statistics Statistics
}

// ExtractorState retains the latest outcome, including a parent fetch failure,
// while Statistics describes only attempts that actually performed extraction.
type ExtractorState struct {
	Latest     ExtractorRun
	Statistics Statistics
	// LastFieldErrors retains every field diagnostic from the last failed
	// extraction after recovery, without retaining previous prices.
	LastFieldErrors FieldFailures
}

type FieldFailures struct {
	Price     *Failure
	BuyPrice  *Failure
	SellPrice *Failure
	Fee       *Failure
}

// FetcherObservation is the materialized storage input for one completed fetch.
// Native errors, HTTP bodies and credentials do not belong in this record.
type FetcherObservation struct {
	Run        FetcherRun
	Extractors []ExtractorObservation
}

type ExtractorObservation struct {
	Run   ExtractorRun
	Quote Quote
}
