package tasks

import (
	"context"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/commands"
	pricedomain "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	calculatorqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/asynq"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/app/pipelines"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
	derivationqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/infra/asynq"
)

type CollectionHandler struct {
	Pipeline     pipelines.Collection
	Events       calculatorqueue.Client
	Publisher    commands.PricePublisher
	MaxBatchSize int
}

func (h CollectionHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var input derivationqueue.CollectionPayload
	if err := decode(task.Payload(), &input); err != nil {
		return failure(err)
	}
	if len(input.AssetCodes) == 0 || len(input.AssetCodes) > h.MaxBatchSize {
		return failure(domain.ErrInvalidInput)
	}
	if err := validation.Codes("asset_codes", input.AssetCodes); err != nil {
		return failure(err)
	}
	runID, ok := asynq.GetTaskID(ctx)
	if !ok {
		return failure(domain.ErrInvalidInput)
	}
	results, err := h.Pipeline.RunByCodes(ctx, runID, input.AssetCodes)
	if err != nil {
		return failure(err)
	}
	return publishResults(ctx, task, h.Events, h.Publisher, results)
}

type ActiveHandler struct {
	Pipeline  pipelines.Collection
	Events    calculatorqueue.Client
	Publisher commands.PricePublisher
}

func (h ActiveHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var input derivationqueue.ActivePayload
	if err := decode(task.Payload(), &input); err != nil {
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
	return publishResults(ctx, task, h.Events, h.Publisher, results)
}

type SourcePriceSavedHandler struct {
	Pipeline  pipelines.Collection
	Events    calculatorqueue.Client
	Publisher commands.PricePublisher
}

func (h SourcePriceSavedHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var input calculatorqueue.PriceSavedPayload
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
	results, err := h.Pipeline.RunBySourceCode(ctx, runID, input.AssetCode)
	if err != nil {
		return failure(err)
	}
	return publishResults(ctx, task, h.Events, h.Publisher, results)
}

type SourcePricesSavedHandler struct {
	Pipeline  pipelines.Collection
	Events    calculatorqueue.Client
	Publisher commands.PricePublisher
}

func (h SourcePricesSavedHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var input calculatorqueue.PricesSavedPayload
	if err := decode(task.Payload(), &input); err != nil {
		return failure(err)
	}
	if len(input.AssetCodes) == 0 {
		return failure(domain.ErrInvalidInput)
	}
	if err := validation.Codes("asset_codes", input.AssetCodes); err != nil {
		return failure(err)
	}
	runID, ok := asynq.GetTaskID(ctx)
	if !ok {
		return failure(domain.ErrInvalidInput)
	}
	results, err := h.Pipeline.RunBySourceCodes(ctx, runID, input.AssetCodes)
	if err != nil {
		return failure(err)
	}
	return publishResults(ctx, task, h.Events, h.Publisher, results)
}
func publishResults(ctx context.Context, task *asynq.Task, events calculatorqueue.Client, publisher commands.PricePublisher, results []pricedomain.Result) error {
	var summary Result
	for _, result := range results {
		summary.add(result)
	}
	receipt, err := commands.PublishPrices(ctx, events, publisher, results)
	summary.EventTaskID = receipt.BubbleTaskID
	summary.DerivationEventTaskID = receipt.DerivationTaskID
	return completePublication(task, summary, err)
}
