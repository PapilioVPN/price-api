// Package extraction interprets materialized fetcher responses without network,
// storage or price-calculation work. Each mapping retains its own field outcomes.
package extraction

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

// Result keeps cacheable observations/run data and inspectable native causes.
type Result struct {
	Quote domain.Quote
	Run   domain.ExtractorRun
	Err   error
}

// Processor reuses compiled paths by extractor identity and configuration revision.
// Document state belongs to each response, not to cached plans or other fetchers.
type Processor struct{ plans sync.Map }

func (p *Processor) Forget(extractorID int64) { p.plans.Delete(extractorID) }

// Extract processes one fetcher's mappings against one already-closed HTTP response.
// An ordinary mapping failure does not interrupt siblings; cancellation returns no
// incomplete results. Parent fetch failures produce skipped, not executed, mappings.
func (p *Processor) Extract(ctx context.Context, input domain.FetcherConfiguration, fetched domain.FetcherRun, response domain.Response) ([]Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if fetched.RunID == "" || (fetched.Status != domain.FetcherSuccess && fetched.Status != domain.FetcherError) {
		return nil, fmt.Errorf("%w: a completed fetch attempt is required", domain.ErrInvalidInput)
	}
	results := make([]Result, 0, len(input.Extractors))
	doc := &document{body: response.Body}
	for _, mapping := range input.Extractors {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result := Result{Quote: domain.Quote{RunID: fetched.RunID, ProviderID: input.ProviderID, SymbolID: mapping.SymbolID, ProviderCode: input.ProviderCode,
			GroupCode: input.GroupCode, FetcherCode: input.Code, ExtractorCode: mapping.Code,
			SymbolCode: mapping.SymbolCode, Currency: mapping.Currency, ObservedAt: fetched.FinishedAt},
			Run: domain.ExtractorRun{RunID: fetched.RunID, FetcherCode: input.Code, ExtractorCode: mapping.Code, SymbolCode: mapping.SymbolCode}}
		if fetched.Status == domain.FetcherError {
			result.Quote.Status, result.Run.Status = domain.ExtractorFetchFailed, domain.ExtractorFetchFailed
			result.Quote.Error, result.Run.Error = fetched.Error, fetched.Error
			result.Run.FinishedAt = fetched.FinishedAt
			result.Quote.Fields = failedFields(mapping, fetched.Error)
			results = append(results, result)
			continue
		}
		result.Run.StartedAt = time.Now()
		prepared, err := p.prepared(mapping)
		if err != nil {
			var cause *domain.ExtractionError
			errors.As(err, &cause)
			result.Err, result.Quote.Error = err, diagnostic(cause)
			result.Quote.Fields = failedFields(mapping, result.Quote.Error)
			result.Run.Error = result.Quote.Error
		} else {
			for _, field := range []struct {
				selector *selector
				target   **domain.FieldResult
			}{
				{prepared.price, &result.Quote.Fields.Price}, {prepared.buy, &result.Quote.Fields.BuyPrice},
				{prepared.sell, &result.Quote.Fields.SellPrice}, {prepared.fee, &result.Quote.Fields.Fee},
			} {
				if field.selector == nil {
					continue
				}
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				value, err := field.selector.extract(doc)
				*field.target = value
				if err != nil {
					result.Err = errors.Join(result.Err, err)
					if value.Error.Kind == domain.FailureInvalidDocument {
						result.Quote.Error, result.Run.Error = value.Error, value.Error
					}
				}
			}
		}
		result.Quote.Status = status(result.Quote.Fields)
		// A corrupt configuration may contain no mappings to carry a field error.
		if result.Quote.Error != nil {
			result.Quote.Status = domain.ExtractorError
		}
		result.Run.Status, result.Run.FinishedAt = result.Quote.Status, time.Now()
		results = append(results, result)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

func (p *Processor) prepared(input domain.ExtractorConfiguration) (*plan, error) {
	if !input.UpdatedAt.IsZero() {
		if cached, found := p.plans.Load(input.ID); found {
			prepared := cached.(*plan)
			if prepared.version.Equal(input.UpdatedAt) {
				return prepared, nil
			}
		}
	}
	prepared, err := prepare(input)
	if err == nil && !input.UpdatedAt.IsZero() {
		p.plans.Store(input.ID, prepared)
	}
	return prepared, err
}

func failedFields(input domain.ExtractorConfiguration, failure *domain.Failure) domain.Fields {
	var fields domain.Fields
	if input.Fields.Price != nil {
		fields.Price = &domain.FieldResult{Status: domain.FieldError, Error: failure}
	}
	if input.Fields.BuyPrice != nil {
		fields.BuyPrice = &domain.FieldResult{Status: domain.FieldError, Error: failure}
	}
	if input.Fields.SellPrice != nil {
		fields.SellPrice = &domain.FieldResult{Status: domain.FieldError, Error: failure}
	}
	if input.Fields.Fee != nil {
		fields.Fee = &domain.FieldResult{Status: domain.FieldError, Error: failure}
	}
	return fields
}
