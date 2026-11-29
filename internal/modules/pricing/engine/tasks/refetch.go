package tasks

import (
	"context"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/pipelines"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	enginequeue "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/asynq"
	settingsservices "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/app/services"
)

// RefetchHandler reads the provider after login without recursively requesting
// login again. A later normal engine run can start a new configured recovery.
type RefetchHandler struct {
	Pipeline pipelines.Collection
	Settings settingsservices.Single
}

func (h RefetchHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var input enginequeue.ProviderPayload
	if err := decode(task.Payload(), &input); err != nil {
		return failure(err)
	}
	if input.ProviderID <= 0 {
		return failure(domain.ErrInvalidInput)
	}
	runID, ok := asynq.GetTaskID(ctx)
	if !ok {
		return failure(domain.ErrInvalidInput)
	}
	settings, err := h.Settings.Get(ctx)
	if err != nil {
		return failure(err)
	}
	results, err := h.Pipeline.RunByProviderID(ctx, runID, input.ProviderID, settings.MaxConcurrentFetches)
	if err != nil {
		return failure(err)
	}
	var summary Result
	for _, result := range results {
		summary.add(result)
	}
	return complete(task, summary)
}
