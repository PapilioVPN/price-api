package tasks

import (
	"context"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/commands"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/pipelines"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	calculatorqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/asynq"
)

type ScheduleConfigurations interface {
	HasSchedule(context.Context, int64) (bool, error)
}

type ScheduledHandler struct {
	Pipeline       pipelines.Single
	Events         calculatorqueue.Client
	Publisher      commands.PricePublisher
	Configurations ScheduleConfigurations
	Schedule       *calculatorqueue.Schedule
}

func (h ScheduledHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var payload calculatorqueue.SinglePayload
	if err := decode(task.Payload(), &payload); err != nil {
		return failure(err)
	}
	runID, ok := asynq.GetTaskID(ctx)
	if !ok {
		return failure(domain.ErrInvalidInput)
	}
	result, err := h.Pipeline.RunScheduled(ctx, runID, payload.AssetID)
	if err != nil {
		return failure(err)
	}
	var summary Result
	if result != nil {
		summary.add(*result)
		summary.EventTaskID, summary.DerivationEventTaskID, err = publishPrice(ctx, h.Events, h.Publisher, *result)
		if err != nil {
			return completePublication(task, summary, err)
		}
	} else {
		// Deleting a catalog asset cascades its SQL settings. Remove the orphan
		// native entry on its next tick, without changing catalog module ownership.
		enabled, err := h.Configurations.HasSchedule(ctx, payload.AssetID)
		if err != nil {
			return failure(err)
		}
		if !enabled {
			if err := h.Schedule.Remove(payload.AssetID); err != nil {
				return failure(err)
			}
		}
	}
	return complete(task, summary)
}
