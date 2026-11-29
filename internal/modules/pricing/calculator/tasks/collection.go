package tasks

import (
	"context"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/commands"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/pipelines"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	calculatorqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/asynq"
)

type CollectionHandler struct {
	Pipeline     pipelines.Collection
	Events       calculatorqueue.Client
	Publisher    commands.PricePublisher
	MaxBatchSize int
}

func (h CollectionHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var payload calculatorqueue.CollectionPayload
	if err := decode(task.Payload(), &payload); err != nil {
		return failure(err)
	}
	if len(payload.AssetIDs) == 0 || len(payload.AssetIDs) > h.MaxBatchSize {
		return failure(domain.ErrInvalidInput)
	}
	runID, ok := asynq.GetTaskID(ctx)
	if !ok {
		return failure(domain.ErrInvalidInput)
	}
	results, err := h.Pipeline.RunByAssetIDs(ctx, runID, payload.AssetIDs)
	if err != nil {
		return failure(err)
	}
	var summary Result
	for _, result := range results {
		summary.add(result)
	}
	summary.EventTaskID, summary.DerivationEventTaskID, err = publishPrices(ctx, h.Events, h.Publisher, results)
	if err != nil {
		return completePublication(task, summary, err)
	}
	return complete(task, summary)
}

// ActiveHandler re-reads the enabled asset set when the queued request executes.
// It does not create periodic schedules or reinterpret explicit single/set runs.
type ActiveHandler struct {
	Pipeline  pipelines.Collection
	Events    calculatorqueue.Client
	Publisher commands.PricePublisher
}

func (h ActiveHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var payload calculatorqueue.ActivePayload
	if err := decode(task.Payload(), &payload); err != nil {
		return failure(err)
	}
	runID, ok := asynq.GetTaskID(ctx)
	if !ok {
		return failure(domain.ErrInvalidInput)
	}
	results, err := h.Pipeline.RunActive(ctx, runID)
	if err != nil {
		return failure(err)
	}
	var summary Result
	for _, result := range results {
		summary.add(result)
	}
	summary.EventTaskID, summary.DerivationEventTaskID, err = publishPrices(ctx, h.Events, h.Publisher, results)
	if err != nil {
		return completePublication(task, summary, err)
	}
	return complete(task, summary)
}
