package tasks

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/pipelines"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	bubblesqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/infra/asynq"
	"github.com/hibiken/asynq"
)

type SingleHandler struct{ Pipeline pipelines.Single }

func (h SingleHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var payload bubblesqueue.SinglePayload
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
	if err != nil {
		return failure(err)
	}
	var summary Result
	summary.add(result)
	return complete(task, summary)
}
