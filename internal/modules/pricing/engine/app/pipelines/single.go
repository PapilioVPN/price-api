package pipelines

import (
	"context"
	"strings"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/execution"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/extraction"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

type SingleConfigurations interface {
	GetByFetcherID(context.Context, int64) (*domain.FetcherConfiguration, error)
}

type SingleStore interface {
	Save(context.Context, domain.FetcherObservation) error
}

// Single borrows pool-backed adapters and shared prepared executors. Configuration
// reads must use a pool, not a caller transaction retained across HTTP requests.
type Single struct {
	Configurations SingleConfigurations
	HTTP           *execution.Executor
	Extraction     *extraction.Processor
	Store          SingleStore
}

// Run independently executes and stores one fetcher. A nil returned error confirms
// storage, even when Result.Err records a source failure. A storage failure returns
// the attempted result and its error; external work and partial Redis effects cannot
// be rolled back. Parent cancellation before storage submits no observation.
func (p Single) Run(ctx context.Context, runID string, fetcherID int64) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if p.Configurations == nil || p.HTTP == nil || p.Extraction == nil || p.Store == nil || fetcherID <= 0 || strings.TrimSpace(runID) == "" {
		return Result{}, domain.ErrInvalidInput
	}
	configuration, err := p.Configurations.GetByFetcherID(ctx, fetcherID)
	if err != nil {
		return Result{}, err
	}
	if configuration == nil {
		p.HTTP.Forget(fetcherID)
		return Result{}, domain.ErrNotFound
	}
	fetched, err := p.HTTP.Execute(ctx, runID, *configuration)
	if err != nil && fetched.Run.RunID == "" {
		return Result{}, err
	}
	result, err := interpret(ctx, p.Extraction, *configuration, fetched)
	if err != nil {
		return Result{}, err
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if err := p.Store.Save(ctx, result.Observation); err != nil {
		return result, err
	}
	return result, nil
}
