package tasks

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/pipelines"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	bubblesqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/infra/asynq"
	"github.com/hibiken/asynq"
)

type CollectionHandler struct {
	Pipeline     pipelines.Collection
	MaxBatchSize int
}

func (h CollectionHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var payload bubblesqueue.CollectionPayload
	if err := decode(task.Payload(), &payload); err != nil {
		return failure(err)
	}
	if len(payload.BubbleCodes) == 0 || len(payload.BubbleCodes) > h.MaxBatchSize {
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

// ActiveHandler re-reads the eligible bubble set when the queued request executes.
// It does not create periodic schedules or reinterpret explicit single/set runs.
type ActiveHandler struct{ Pipeline pipelines.Collection }

func (h ActiveHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var payload bubblesqueue.ActivePayload
	if err := decode(task.Payload(), &payload); err != nil {
		return failure(err)
	}
	runID, ok := asynq.GetTaskID(ctx)
	if !ok {
		return failure(domain.ErrInvalidRun)
	}
	results, err := h.Pipeline.RunActive(ctx, runID)
	if err != nil {
		return failure(err)
	}
	var summary Result
	for _, result := range results {
		summary.add(result)
	}
	return complete(task, summary)
}
