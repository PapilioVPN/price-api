package tasks

import (
	"context"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/services"
	calculatorqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/asynq"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/app/pipelines"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
	derivationqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/infra/asynq"
)

type SingleHandler struct {
	Pipeline  pipelines.Single
	Events    calculatorqueue.Client
	Publisher services.PricePublisher
}

func (h SingleHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var input derivationqueue.SinglePayload
	if err := decode(task.Payload(), &input); err != nil {
		return failure(err)
	}
	if err := validation.Code("asset_code", input.AssetCode); err != nil {
		return failure(err)
	}
	runID, ok := asynq.GetTaskID(ctx)
	if !ok {
		return failure(domain.ErrInvalidInput)
	}
	result, err := h.Pipeline.Run(ctx, runID, input.AssetCode)
	if err != nil {
		return failure(err)
	}
	var summary Result
	summary.add(result)
	receipt, err := services.PublishPrice(ctx, h.Events, h.Publisher, result)
	summary.EventTaskID = receipt.BubbleTaskID
	summary.DerivationEventTaskID = receipt.DerivationTaskID
	return completePublication(task, summary, err)
}
