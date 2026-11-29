// Package representation defines the explicit JSON contract for cached calculator results.
package representation

import (
	"time"

	symboldomain "github.com/PapilioVPN/price-api/internal/modules/catalog/symbols/domain"
	domain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	engineview "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/httpapi/observations/representation"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
)

type Failure struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

type QuoteDecision struct {
	Quote            engineview.Quote       `json:"quote"`
	Reason           domain.SelectionReason `json:"reason"`
	Conversion       *ConvertedAmounts      `json:"conversion"`
	ConversionPolicy *Conversion            `json:"conversion_policy"`
	Error            *Failure               `json:"error"`
}

type Result struct {
	RunID           string                     `json:"run_id"`
	AssetID         int64                      `json:"asset_id"`
	AssetCode       string                     `json:"asset_code"`
	CalculatedAt    time.Time                  `json:"calculated_at"`
	Status          domain.Status              `json:"status"`
	Currency        symboldomain.Currency      `json:"currency"`
	Aggregation     settingsdomain.Aggregation `json:"aggregation"`
	GroupPriorities []GroupPriority            `json:"group_priorities"`
	GroupCode       string                     `json:"group_code"`
	Amounts
	ObservedAt time.Time        `json:"observed_at"`
	Decisions  []QuoteDecision  `json:"decisions"`
	Derivation *DerivationTrace `json:"derivation,omitempty"`
	Error      *Failure         `json:"error"`
}

func FailureOf(value *domain.Failure) *Failure {
	if value == nil {
		return nil
	}
	return &Failure{Kind: value.Kind, Message: value.Message}
}

func QuoteDecisionOf(value domain.QuoteDecision) QuoteDecision {
	return QuoteDecision{Quote: engineview.QuoteOf(value.Quote), Reason: value.Reason, Conversion: ConvertedAmountsOf(value.Conversion), ConversionPolicy: ConversionOf(value.ConversionPolicy), Error: FailureOf(value.Error)}
}

func ResultOf(value domain.Result) Result {
	decisions := make([]QuoteDecision, len(value.Decisions))
	for i, item := range value.Decisions {
		decisions[i] = QuoteDecisionOf(item)
	}
	return Result{RunID: value.RunID, AssetID: value.AssetID, AssetCode: value.AssetCode, CalculatedAt: value.CalculatedAt, Status: value.Status, Currency: value.Currency, Aggregation: value.Aggregation, GroupPriorities: GroupPrioritiesOf(value.GroupPriorities), GroupCode: value.GroupCode, Amounts: AmountsOf(value.Amounts), ObservedAt: value.ObservedAt, Decisions: decisions, Derivation: DerivationTraceOf(value.Derivation), Error: FailureOf(value.Error)}
}
