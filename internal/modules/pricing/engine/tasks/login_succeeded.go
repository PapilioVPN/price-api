package tasks

import (
	"context"
	"encoding/json"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	enginequeue "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/asynq"
	loginqueue "github.com/PapilioVPN/price-api/internal/modules/sources/logins/infra/asynq"
)

// LoginSucceededHandler transfers the committed-login event to engine-owned work
// with the engine's queue and execution limits, without reading configuration.
type LoginSucceededHandler struct{ Queue enginequeue.Client }

func (h LoginSucceededHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var event loginqueue.Payload
	if err := decode(task.Payload(), &event); err != nil {
		return failure(err)
	}
	if event.ProviderID <= 0 {
		return failure(domain.ErrInvalidInput)
	}
	run, err := h.Queue.EnqueueRefetch(ctx, event.ProviderID)
	if err != nil {
		return failure(err)
	}
	data, err := json.Marshal(struct {
		ProviderID int64  `json:"provider_id"`
		TaskID     string `json:"refetch_task_id"`
		Queue      string `json:"queue"`
	}{event.ProviderID, run.ID, run.Queue})
	if err != nil {
		return failure(err)
	}
	_, err = task.ResultWriter().Write(data)
	if err != nil {
		return failure(err)
	}
	return nil
}
