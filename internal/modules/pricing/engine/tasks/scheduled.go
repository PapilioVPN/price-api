package tasks

import (
	"context"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/pipelines"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	enginequeue "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/asynq"
	settingsservices "github.com/PapilioVPN/price-api/internal/modules/pricing/settings/app/services"
	loginrecovery "github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/recovery"
)

// ScheduledHandler rechecks enablement so queued ticks do no source work after
// scheduling is disabled. Manual ActiveHandler intentionally does not use this gate.
type ScheduledHandler struct {
	Recovery loginrecovery.Collection
	Pipeline pipelines.Collection
	Settings settingsservices.Single
}

func (h ScheduledHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var payload enginequeue.ActivePayload
	if err := decode(task.Payload(), &payload); err != nil {
		return failure(err)
	}
	runID, ok := asynq.GetTaskID(ctx)
	if !ok {
		return failure(domain.ErrInvalidInput)
	}
	settings, err := h.Settings.Get(ctx)
	if err != nil {
		return failure(err)
	}
	var summary Result
	if !settings.EngineEnabled {
		return complete(task, summary)
	}
	results, err := h.Pipeline.RunActive(ctx, runID, settings.MaxConcurrentFetches)
	if err != nil {
		return failure(err)
	}
	summary, err = afterCollection(ctx, h.Recovery, results)
	if err != nil {
		return failure(err)
	}
	return complete(task, summary)
}
