package domain

import (
	"time"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	conversiondomain "github.com/PapilioVPN/price-api/internal/modules/pricing/conversions/domain"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	"github.com/PapilioVPN/price-api/internal/shared/money"
)

// Run identifies accepted asynchronous work, not a completed calculation.
type Run struct {
	ID    string
	Queue string
}

// Configuration is a materialized calculation input, without live SQL resources.
// Manual reads do not require the per-asset schedule to be enabled.
type Configuration struct {
	AssetID         int64
	AssetCode       string
	ScheduleEnabled bool
	Aggregation     settingsdomain.Aggregation
	GroupPriorities []settingsdomain.GroupPriority
	Symbols         []SymbolConfiguration
}

// Schedule is the small projection required to register a periodic asset task.
type Schedule struct {
	AssetID  int64
	Interval time.Duration
}

type SymbolConfiguration struct {
	Code       string
	Currency   symboldomain.Currency
	Conversion *conversiondomain.Conversion
	Extractors []ExtractorIdentity
}

// ExtractorIdentity prevents removed, moved or disabled source definitions from
// contributing an observation that remains in the latest-value cache.
type ExtractorIdentity struct {
	ExtractorCode string
	FetcherCode   string
	ProviderCode  string
	GroupCode     string
}

// Result is the latest attempt and its complete calculation trace. A successful
// result can also be published as the final asset price, addressed by AssetCode.
type Result struct {
	RunID           string
	AssetID         int64
	AssetCode       string
	CalculatedAt    time.Time
	Status          Status
	Currency        symboldomain.Currency
	Aggregation     settingsdomain.Aggregation
	GroupPriorities []settingsdomain.GroupPriority
	GroupCode       string
	Amounts         money.Amounts
	ObservedAt      time.Time
	Decisions       []QuoteDecision
	Derivation      *DerivationTrace `json:",omitempty"`
	Error           *Failure
}

type Status string

const (
	StatusSuccess     Status = "success"
	StatusUnavailable Status = "unavailable"
	StatusError       Status = "error"
)

type Failure struct {
	Kind    string
	Message string
}
