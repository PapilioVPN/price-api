package tasks

import (
	"context"
	"errors"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/pipelines"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	bubblequeue "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/infra/asynq"
	"github.com/hibiken/asynq"
)

type AutomaticSingleHandler struct{ Pipeline pipelines.Single }
type AutomaticCollectionHandler struct{ Pipeline pipelines.Collection }

// Missing/inactive bubble settings are a normal skip for a saved asset price.
// Manual requests retain their existing terminal not-found behavior.
func (h AutomaticSingleHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var payload bubblequeue.SinglePayload
	if err := decode(task.Payload(), &payload); err != nil {
		return failure(err)
	}
	if !validCode(payload.BubbleCode) {
		return failure(domain.ErrInvalidRun)
	}
	runID, ok := asynq.GetTaskID(ctx)
	if !ok {
		return failure(domain.ErrInvalidRun)
	}
	result, err := h.Pipeline.Run(ctx, runID, payload.BubbleCode)
	if errors.Is(err, domain.ErrNotFound) {
		return complete(task, Result{})
	}
	if err != nil {
		return failure(err)
	}
	var summary Result
	summary.add(result)
	return complete(task, summary)
}

// Internal active-set events may exceed HTTP's explicit-request batch bound.
// Use one native collection pipeline, without per-code jobs or scalar calls.
func (h AutomaticCollectionHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var payload bubblequeue.CollectionPayload
	if err := decode(task.Payload(), &payload); err != nil {
		return failure(err)
	}
	if len(payload.BubbleCodes) == 0 {
		return failure(domain.ErrInvalidRun)
	}
	for _, code := range payload.BubbleCodes {
		if !validCode(code) {
			return failure(domain.ErrInvalidRun)
		}
	}
	runID, ok := asynq.GetTaskID(ctx)
	if !ok {
		return failure(domain.ErrInvalidRun)
	}
	results, err := h.Pipeline.RunByCodes(ctx, runID, payload.BubbleCodes)
	if err != nil {
		return failure(err)
	}
	var summary Result
	for _, result := range results {
		summary.add(result)
	}
	return complete(task, summary)
}
