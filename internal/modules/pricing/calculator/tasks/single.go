package tasks

import (
	"context"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/commands"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/pipelines"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	calculatorqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/asynq"
)

type SingleHandler struct {
	Pipeline  pipelines.Single
	Events    calculatorqueue.Client
	Publisher commands.PricePublisher
}

func (h SingleHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var payload calculatorqueue.SinglePayload
	if err := decode(task.Payload(), &payload); err != nil {
		return failure(err)
	}
	runID, ok := asynq.GetTaskID(ctx)
	if !ok {
		return failure(domain.ErrInvalidInput)
	}
	result, err := h.Pipeline.Run(ctx, runID, payload.AssetID)
	if err != nil {
		return failure(err)
	}
	var summary Result
	summary.add(result)
	summary.EventTaskID, summary.DerivationEventTaskID, err = publishPrice(ctx, h.Events, h.Publisher, result)
	if err != nil {
		return completePublication(task, summary, err)
	}
	return complete(task, summary)
}
