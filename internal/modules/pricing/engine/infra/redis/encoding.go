package redis

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"

	chartdomain "github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

type stateWrite struct {
	key      string
	values   map[string]string
	executed bool
	failed   bool
}

type quoteWrite struct {
	key, field string
	value      []byte
}
type observationWrite struct {
	fetcher    stateWrite
	extractors []stateWrite
	quotes     []quoteWrite
}

// prepare serializes the complete aggregate before any command is submitted.
func prepare(input domain.FetcherObservation) (observationWrite, error) {
	var result observationWrite
	run := input.Run
	if run.FetcherCode == "" || (run.Status != domain.FetcherSuccess && run.Status != domain.FetcherError) {
		return result, domain.ErrInvalidInput
	}
	latest, err := json.Marshal(run)
	if err != nil {
		return result, err
	}
	result.fetcher = stateWrite{key: fetcherKey(run.FetcherCode), values: map[string]string{"latest": string(latest)},
		executed: true, failed: run.Status == domain.FetcherError}
	if err := result.fetcher.outcome(run.FinishedAt, run.Error, run.Status == domain.FetcherSuccess); err != nil {
		return result, err
	}
	for _, extraction := range input.Extractors {
		run, quote := extraction.Run, extraction.Quote
		if quote.SymbolCode == "" || quote.ExtractorCode == "" || run.ExtractorCode != quote.ExtractorCode {
			return result, domain.ErrInvalidInput
		}
		switch run.Status {
		case domain.ExtractorSuccess, domain.ExtractorPartial, domain.ExtractorError, domain.ExtractorMarketClosed, domain.ExtractorFetchFailed:
		default:
			return result, domain.ErrInvalidInput
		}
		latest, err := json.Marshal(run)
		if err != nil {
			return result, err
		}
		state := stateWrite{key: extractorKey(run.ExtractorCode), values: map[string]string{"latest": string(latest)},
			executed: run.Status != domain.ExtractorFetchFailed,
			failed:   run.Status == domain.ExtractorError || run.Status == domain.ExtractorPartial}
		if err := state.outcome(run.FinishedAt, run.Error, run.Status == domain.ExtractorSuccess); err != nil {
			return result, err
		}
		if state.failed {
			fields := domain.FieldFailures{}
			if quote.Fields.Price != nil {
				fields.Price = quote.Fields.Price.Error
			}
			if quote.Fields.BuyPrice != nil {
				fields.BuyPrice = quote.Fields.BuyPrice.Error
			}
			if quote.Fields.SellPrice != nil {
				fields.SellPrice = quote.Fields.SellPrice.Error
			}
			if quote.Fields.Fee != nil {
				fields.Fee = quote.Fields.Fee.Error
			}
			encoded, err := json.Marshal(fields)
			if err != nil {
				return result, err
			}
			state.values["last_field_errors"] = string(encoded)
		}
		encoded, err := json.Marshal(quote)
		if err != nil {
			return result, err
		}
		result.extractors = append(result.extractors, state)
		result.quotes = append(result.quotes, quoteWrite{key: quotesKey(quote.SymbolCode), field: quote.ExtractorCode, value: encoded})
	}
	return result, nil
}

func (s *stateWrite) outcome(at time.Time, failure *domain.Failure, success bool) error {
	if s.failed {
		encoded, err := json.Marshal(failure)
		if err != nil {
			return err
		}
		s.values["last_error_at"], s.values["last_error"] = at.Format(time.RFC3339Nano), string(encoded)
	} else if s.executed {
		s.values["consecutive_errors"] = "0"
		if success {
			s.values["last_success_at"] = at.Format(time.RFC3339Nano)
		}
	}
	return nil
}

func (s stateWrite) queue(ctx context.Context, pipe redis.Pipeliner) {
	pipe.HSet(ctx, s.key, s.values)
	if s.executed {
		pipe.HIncrBy(ctx, s.key, "runs", 1)
	}
	if s.failed {
		pipe.HIncrBy(ctx, s.key, "errors", 1)
		pipe.HIncrBy(ctx, s.key, "consecutive_errors", 1)
	}
}

func (w observationWrite) queue(ctx context.Context, pipe redis.Pipeliner) {
	w.fetcher.queue(ctx, pipe)
	for _, state := range w.extractors {
		state.queue(ctx, pipe)
	}
	for _, quote := range w.quotes {
		pipe.HSet(ctx, quote.key, quote.field, quote.value)
	}
}

func chartObservations(input domain.FetcherObservation) []chartdomain.Observation {
	var values []chartdomain.Observation
	for _, extraction := range input.Extractors {
		quote := extraction.Quote
		if quote.Fields.Price == nil || quote.Fields.Price.Status != domain.FieldAvailable || quote.Fields.Price.Value == nil {
			continue
		}
		values = append(values, chartdomain.Observation{ID: fmt.Sprintf("s:%d:%d:%d:%s", quote.ProviderID, quote.SymbolID, quote.ObservedAt.UnixNano(), quote.RunID),
			ProviderID: quote.ProviderID, SymbolID: quote.SymbolID, Timestamp: quote.ObservedAt.UnixMilli(), Price: *quote.Fields.Price.Value})
	}
	return values
}
