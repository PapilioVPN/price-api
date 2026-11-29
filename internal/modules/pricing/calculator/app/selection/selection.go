// Package selection selects and aggregates cached observations without I/O.
package selection

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	enginedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	settingsdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/domain"
	"github.com/PapilioVPN/price-api/internal/shared/money"
)

// Select tries configured groups in stable priority order, falling through even
// when an entire group is closed. Each provider contributes its newest usable
// observation as one vote; an invalid newer observation cannot replace that vote.
// Equal timestamps prefer the lexically smaller extractor/fetcher/run identity,
// so unordered Redis hash reads do not change the result. Inputs are not mutated.
func Select(policy domain.SelectionPolicy, quotes []enginedomain.Quote) (domain.Selection, error) {
	result := domain.Selection{SymbolCode: policy.SymbolCode, Currency: policy.Currency,
		Aggregation: policy.Aggregation, Decisions: make([]domain.QuoteDecision, len(quotes))}
	if err := validateAggregation(policy.Aggregation); err != nil {
		return result, err
	}
	amounts := make([]money.Amounts, len(quotes))
	for i, quote := range quotes {
		reason := domain.ReasonGroupNotReached
		switch {
		case quote.SymbolCode != policy.SymbolCode:
			reason = domain.ReasonSymbolMismatch
		case quote.Currency != policy.Currency:
			reason = domain.ReasonCurrencyMismatch
		}
		result.Decisions[i] = domain.QuoteDecision{Quote: quote, Reason: reason}
		amounts[i] = AvailableAmounts(quote.Fields)
	}
	selected := selectGroups(policy.Aggregation, policy.GroupPriorities, result.Decisions, amounts)
	result.GroupCode, result.Amounts, result.ObservedAt = selected.group, selected.amounts, selected.at
	return result, nil
}

// SelectAsset uses the same group/provider policy on normalized amounts. Original
// quotes and conversion traces stay intact; their identities are never rewritten.
func SelectAsset(policy domain.AssetPolicy, inputs []domain.QuoteDecision) (domain.AssetSelection, error) {
	result := domain.AssetSelection{AssetCode: policy.AssetCode, Currency: policy.Currency,
		Aggregation: policy.Aggregation, Decisions: slices.Clone(inputs)}
	if err := validateAggregation(policy.Aggregation); err != nil {
		return result, err
	}
	amounts := make([]money.Amounts, len(inputs))
	for i, input := range inputs {
		if input.Reason != "" {
			continue
		}
		result.Decisions[i].Reason = domain.ReasonGroupNotReached
		switch {
		case input.Conversion == nil:
			result.Decisions[i].Reason = domain.ReasonConversionUnavailable
		case input.Conversion.AssetCode != policy.AssetCode:
			result.Decisions[i].Reason = domain.ReasonConfigurationMismatch
		case input.Conversion.Currency != policy.Currency:
			result.Decisions[i].Reason = domain.ReasonCurrencyMismatch
		default:
			amounts[i] = input.Conversion.Amounts
		}
	}
	selected := selectGroups(policy.Aggregation, policy.GroupPriorities, result.Decisions, amounts)
	result.GroupCode, result.Amounts, result.ObservedAt = selected.group, selected.amounts, selected.at
	return result, nil
}

type groupSelection struct {
	group   string
	amounts money.Amounts
	at      time.Time
}

func selectGroups(rule settingsdomain.Aggregation, priorities []settingsdomain.GroupPriority, decisions []domain.QuoteDecision, amounts []money.Amounts) groupSelection {
	groups := slices.Clone(priorities)
	slices.SortStableFunc(groups, func(a, b settingsdomain.GroupPriority) int { return cmp.Compare(a.Priority, b.Priority) })
	byGroup := make(map[string][]int, len(groups))
	for _, group := range groups {
		byGroup[group.GroupCode] = nil
	}
	for i := range decisions {
		if decisions[i].Reason != domain.ReasonGroupNotReached {
			continue
		}
		if _, configured := byGroup[decisions[i].Quote.GroupCode]; !configured {
			decisions[i].Reason = domain.ReasonGroupNotSelected
			continue
		}
		byGroup[decisions[i].Quote.GroupCode] = append(byGroup[decisions[i].Quote.GroupCode], i)
	}
	for _, group := range groups {
		winners := make(map[string]int)
		for _, i := range byGroup[group.GroupCode] {
			quote := decisions[i].Quote
			if reason := unavailableReason(quote); reason != "" {
				decisions[i].Reason = reason
				continue
			}
			if amounts[i].Price == nil && amounts[i].BuyPrice == nil && amounts[i].SellPrice == nil {
				decisions[i].Reason = domain.ReasonUnavailable
				continue
			}
			previous, found := winners[quote.ProviderCode]
			if found && !preferred(quote, decisions[previous].Quote) {
				decisions[i].Reason = domain.ReasonSuperseded
				continue
			}
			if found {
				decisions[previous].Reason = domain.ReasonSuperseded
			}
			winners[quote.ProviderCode] = i
			decisions[i].Reason = domain.ReasonSelected
		}
		if len(winners) == 0 {
			continue
		}
		result := groupSelection{group: group.GroupCode}
		var price, buy, sell, fee []int64
		for _, i := range winners {
			value := amounts[i]
			price = appendPresent(price, value.Price)
			buy = appendPresent(buy, value.BuyPrice)
			sell = appendPresent(sell, value.SellPrice)
			fee = appendPresent(fee, value.Fee)
			if decisions[i].Quote.ObservedAt.After(result.at) {
				result.at = decisions[i].Quote.ObservedAt
			}
		}
		result.amounts = money.Amounts{Price: aggregate(price, rule), BuyPrice: aggregate(buy, rule),
			SellPrice: aggregate(sell, rule), Fee: aggregate(fee, rule)}
		return result
	}
	return groupSelection{}
}

// AvailableAmounts preserves only explicitly available fields; errors, closed
// markets and omitted mappings never leak an old or partially parsed value.
func AvailableAmounts(fields enginedomain.Fields) money.Amounts {
	var result money.Amounts
	for _, pair := range []struct {
		in  *enginedomain.FieldResult
		out **int64
	}{
		{fields.Price, &result.Price}, {fields.BuyPrice, &result.BuyPrice},
		{fields.SellPrice, &result.SellPrice}, {fields.Fee, &result.Fee},
	} {
		if available(pair.in) {
			*pair.out = pair.in.Value
		}
	}
	return result
}

func appendPresent(values []int64, value *int64) []int64 {
	if value != nil {
		return append(values, *value)
	}
	return values
}

func unavailableReason(quote enginedomain.Quote) domain.SelectionReason {
	if quote.Status == enginedomain.ExtractorMarketClosed {
		return domain.ReasonMarketClosed
	}
	if quote.Error != nil || quote.Metadata.QuoteIssue != nil ||
		(quote.Status != enginedomain.ExtractorSuccess && quote.Status != enginedomain.ExtractorPartial) {
		return domain.ReasonUnavailable
	}
	for _, field := range []*enginedomain.FieldResult{quote.Fields.Price, quote.Fields.BuyPrice, quote.Fields.SellPrice} {
		if available(field) {
			return ""
		}
	}
	for _, field := range []*enginedomain.FieldResult{quote.Fields.Price, quote.Fields.BuyPrice, quote.Fields.SellPrice} {
		if field != nil && field.Status == enginedomain.FieldMarketClosed {
			return domain.ReasonMarketClosed
		}
	}
	return domain.ReasonUnavailable
}

func preferred(candidate, previous enginedomain.Quote) bool {
	if !candidate.ObservedAt.Equal(previous.ObservedAt) {
		return candidate.ObservedAt.After(previous.ObservedAt)
	}
	for _, pair := range [][2]string{{candidate.ExtractorCode, previous.ExtractorCode},
		{candidate.FetcherCode, previous.FetcherCode}, {candidate.RunID, previous.RunID}} {
		if compared := strings.Compare(pair[0], pair[1]); compared != 0 {
			return compared < 0
		}
	}
	return false
}

func available(field *enginedomain.FieldResult) bool {
	return field != nil && field.Status == enginedomain.FieldAvailable && field.Value != nil && field.Error == nil
}
