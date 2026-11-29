package execution

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

// Execute fetches one configuration directly, without constructing a batch.
// Ordinary request failures retain their run/response and return a safe native cause.
// Parent cancellation returns no completed outcome for persistence.
func (e *Executor) Execute(ctx context.Context, runID string, input domain.FetcherConfiguration) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if e.Gateway == nil || strings.TrimSpace(runID) == "" {
		return Result{}, fmt.Errorf("%w: gateway and run ID are required", domain.ErrInvalidInput)
	}
	started := time.Now()
	request, err := e.request(input)
	var response domain.Response
	if err == nil {
		response, err = e.Gateway.Do(ctx, request)
	}
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	result := outcome(runID, input, started, response, err)
	return result, result.Err
}
