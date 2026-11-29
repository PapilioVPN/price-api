package tasks

import (
	"context"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/pipelines"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
	enginequeue "github.com/PapilioVPN/price-api/internal/modules/pricing/engine/infra/asynq"
	loginrecovery "github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/recovery"
)

type SingleHandler struct {
	Pipeline pipelines.Single
	Recovery loginrecovery.Single
}

func (h SingleHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var payload enginequeue.SinglePayload
	if err := decode(task.Payload(), &payload); err != nil {
		return failure(err)
	}
	if payload.FetcherID <= 0 {
		return failure(domain.ErrInvalidInput)
	}
	runID, ok := asynq.GetTaskID(ctx)
	if !ok {
		return failure(domain.ErrInvalidInput)
	}
	result, err := h.Pipeline.Run(ctx, runID, payload.FetcherID)
	if err != nil {
		return failure(err)
	}
	var summary Result
	summary.add(result)
	requested, err := h.Recovery.Request(ctx, result.Recovery)
	if err != nil {
		return failure(err)
	}
	if requested {
		summary.LoginRequests = 1
	}
	return complete(task, summary)
}
