package pipelines

import (
	"context"
	"strings"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/execution"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/extraction"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

type CollectionConfigurations interface {
	GetActive(context.Context) ([]domain.FetcherConfiguration, error)
	GetByFetcherIDs(context.Context, []int64) ([]domain.FetcherConfiguration, error)
	GetByProviderID(context.Context, int64) ([]domain.FetcherConfiguration, error)
}

type CollectionStore interface {
	SaveMany(context.Context, []domain.FetcherObservation) error
}

// Collection uses native set reads and one set write, never repeated Single.Run.
// maxConcurrent is explicit execution configuration, without a fallback default.
// Source failures remain in Result.Err; returned errors identify coordination or
// persistence failure. A failed write may already have applied some Redis effects.
type Collection struct {
	Configurations CollectionConfigurations
	HTTP           *execution.Executor
	Extraction     *extraction.Processor
	Store          CollectionStore
}

func (p Collection) RunActive(ctx context.Context, runID string, maxConcurrent int) ([]Result, error) {
	if err := p.validate(ctx, runID, maxConcurrent); err != nil {
		return nil, err
	}
	inputs, err := p.Configurations.GetActive(ctx)
	if err != nil {
		return nil, err
	}
	return p.run(ctx, runID, inputs, maxConcurrent)
}

func (p Collection) RunByFetcherIDs(ctx context.Context, runID string, fetcherIDs []int64, maxConcurrent int) ([]Result, error) {
	if err := p.validate(ctx, runID, maxConcurrent); err != nil {
		return nil, err
	}
	for _, id := range fetcherIDs {
		if id <= 0 {
			return nil, domain.ErrInvalidInput
		}
	}
	inputs, err := p.Configurations.GetByFetcherIDs(ctx, fetcherIDs)
	if err != nil {
		return nil, err
	}
	return p.run(ctx, runID, inputs, maxConcurrent)
}

// RunByProviderID is the provider-scoped execution path for a later login-recovery
// caller. Reading one provider is a native aggregate query, not per-fetcher reads.
func (p Collection) RunByProviderID(ctx context.Context, runID string, providerID int64, maxConcurrent int) ([]Result, error) {
	if err := p.validate(ctx, runID, maxConcurrent); err != nil {
		return nil, err
	}
	if providerID <= 0 {
		return nil, domain.ErrInvalidInput
	}
	inputs, err := p.Configurations.GetByProviderID(ctx, providerID)
	if err != nil {
		return nil, err
	}
	return p.run(ctx, runID, inputs, maxConcurrent)
}

func (p Collection) validate(ctx context.Context, runID string, maxConcurrent int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if p.Configurations == nil || p.HTTP == nil || p.Extraction == nil || p.Store == nil || strings.TrimSpace(runID) == "" || maxConcurrent <= 0 {
		return domain.ErrInvalidInput
	}
	return nil
}

// run coordinates the collection phases after its owning read has materialized
// the entire set. Results follow configuration order and retain independent errors.
func (p Collection) run(ctx context.Context, runID string, inputs []domain.FetcherConfiguration, maxConcurrent int) ([]Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(inputs) == 0 {
		return []Result{}, nil
	}
	fetched, err := p.HTTP.ExecuteMany(ctx, runID, inputs, maxConcurrent)
	if err != nil {
		return nil, err
	}
	results := make([]Result, len(inputs))
	observations := make([]domain.FetcherObservation, len(inputs))
	for i, input := range inputs {
		result, err := interpret(ctx, p.Extraction, input, fetched[i])
		if err != nil {
			return nil, err
		}
		results[i], observations[i] = result, result.Observation
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := p.Store.SaveMany(ctx, observations); err != nil {
		return results, err
	}
	return results, nil
}
