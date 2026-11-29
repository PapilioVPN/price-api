package tasks

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/pipelines"
	loginqueue "github.com/PapilioVPN/price-api/internal/modules/sources/logins/infra/asynq"
)

type AutomaticHandler struct {
	Pipeline pipelines.Single
	Events   loginqueue.Client
}

func (h AutomaticHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var payload loginqueue.Payload
	if err := json.Unmarshal(task.Payload(), &payload); err != nil || payload.ProviderID <= 0 {
		return errors.Join(errors.New("invalid automatic login task payload"), asynq.SkipRetry)
	}
	if _, err := h.Pipeline.RunAutomatic(ctx, payload.ProviderID); err != nil {
		return failure(err)
	}
	return complete(ctx, task, payload.ProviderID, h.Events)
}
