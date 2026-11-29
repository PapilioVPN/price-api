package execution

import (
	"context"
	"fmt"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

// ExecuteMany sends a materialized configuration set with native bounded concurrency.
// Results preserve input order. A source failure stays in its own Result; parent
// cancellation waits for cleanup and returns no incomplete batch for persistence.
func (e *Executor) ExecuteMany(ctx context.Context, runID string, inputs []domain.FetcherConfiguration, maxConcurrent int) ([]Result, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if e.Gateway == nil || strings.TrimSpace(runID) == "" || maxConcurrent <= 0 {
		return nil, fmt.Errorf("%w: gateway, run ID and positive concurrency are required", domain.ErrInvalidInput)
	}
	results := make([]Result, len(inputs))
	if len(inputs) == 0 {
		return results, nil
	}
	group, workCtx := errgroup.WithContext(ctx)
	group.SetLimit(min(maxConcurrent, len(inputs)))
	for i, input := range inputs {
		if ctx.Err() != nil {
			break
		}
		group.Go(func() error {
			if err := workCtx.Err(); err != nil {
				return err
			}
			started := time.Now()
			request, err := e.request(input)
			var response domain.Response
			if err == nil {
				response, err = e.Gateway.Do(workCtx, request)
			}
			if err := workCtx.Err(); err != nil {
				return err
			}
			results[i] = outcome(runID, input, started, response, err)
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return results, nil
}
