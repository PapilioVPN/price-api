package domain

import (
	"time"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	calculatordomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
)

// Run identifies queued work, not a completed valuation.
type Run struct {
	ID    string
	Queue string
}

// Result retains both sides of price = asset.price - reference.price, in the
// same smallest currency unit. Buy/sell amounts and fees remain in the inputs;
// they do not substitute for price or introduce additional bubble calculations.
type Result struct {
	RunID        string
	BubbleCode   string
	CalculatedAt time.Time
	Status       Status
	Currency     symboldomain.Currency
	Price        *int64
	Settings     Settings
	Asset        *calculatordomain.Result
	Reference    *calculatordomain.Result
	Error        *Failure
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
