package tasks

import (
	"context"
	"encoding/json"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
	bubblequeue "github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/infra/asynq"
	calculatorqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/asynq"
	"github.com/hibiken/asynq"
)

// Saved-price consumers transfer work to the bubble queue and its own policy.
// They perform no configuration/price reads and never publish calculator work.
type PriceSavedHandler struct{ Queue bubblequeue.Client }
type PricesSavedHandler struct{ Queue bubblequeue.Client }

func (h PriceSavedHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var event calculatorqueue.PriceSavedPayload
	if err := decode(task.Payload(), &event); err != nil {
		return failure(err)
	}
	if !validCode(event.AssetCode) {
		return failure(domain.ErrInvalidRun)
	}
	run, err := h.Queue.EnqueueAutomatic(ctx, event.AssetCode)
	if err != nil {
		return failure(err)
	}
	return completeFollowup(task, run)
}

func (h PricesSavedHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var event calculatorqueue.PricesSavedPayload
	if err := decode(task.Payload(), &event); err != nil {
		return failure(err)
	}
	if len(event.AssetCodes) == 0 {
		return failure(domain.ErrInvalidRun)
	}
	for _, code := range event.AssetCodes {
		if !validCode(code) {
			return failure(domain.ErrInvalidRun)
		}
	}
	run, err := h.Queue.EnqueueAutomaticMany(ctx, event.AssetCodes)
	if err != nil {
		return failure(err)
	}
	return completeFollowup(task, run)
}

func completeFollowup(task *asynq.Task, run domain.Run) error {
	data, err := json.Marshal(struct {
		TaskID string `json:"bubble_task_id"`
		Queue  string `json:"queue"`
	}{run.ID, run.Queue})
	if err != nil {
		return failure(err)
	}
	if _, err := task.ResultWriter().Write(data); err != nil {
		return failure(err)
	}
	return nil
}
