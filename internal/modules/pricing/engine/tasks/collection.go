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

type CollectionHandler struct {
	Recovery     loginrecovery.Collection
	Pipeline     pipelines.Collection
	Settings     settingsservices.Single
	MaxBatchSize int
}

func (h CollectionHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var payload enginequeue.CollectionPayload
	if err := decode(task.Payload(), &payload); err != nil {
		return failure(err)
	}
	if len(payload.FetcherIDs) == 0 || len(payload.FetcherIDs) > h.MaxBatchSize {
		return failure(domain.ErrInvalidInput)
	}
	for _, id := range payload.FetcherIDs {
		if id <= 0 {
			return failure(domain.ErrInvalidInput)
		}
	}
	runID, ok := asynq.GetTaskID(ctx)
	if !ok {
		return failure(domain.ErrInvalidInput)
	}
	settings, err := h.Settings.Get(ctx)
	if err != nil {
		return failure(err)
	}
	results, err := h.Pipeline.RunByFetcherIDs(ctx, runID, payload.FetcherIDs, settings.MaxConcurrentFetches)
	if err != nil {
		return failure(err)
	}
	summary, err := afterCollection(ctx, h.Recovery, results)
	if err != nil {
		return failure(err)
	}
	return complete(task, summary)
}

type ActiveHandler struct {
	Recovery loginrecovery.Collection
	Pipeline pipelines.Collection
	Settings settingsservices.Single
}

func (h ActiveHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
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
	results, err := h.Pipeline.RunActive(ctx, runID, settings.MaxConcurrentFetches)
	if err != nil {
		return failure(err)
	}
	summary, err := afterCollection(ctx, h.Recovery, results)
	if err != nil {
		return failure(err)
	}
	return complete(task, summary)
}

type ProviderHandler struct {
	Recovery loginrecovery.Collection
	Pipeline pipelines.Collection
	Settings settingsservices.Single
}

func (h ProviderHandler) ProcessTask(ctx context.Context, task *asynq.Task) error {
	var payload enginequeue.ProviderPayload
	if err := decode(task.Payload(), &payload); err != nil {
		return failure(err)
	}
	if payload.ProviderID <= 0 {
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
	results, err := h.Pipeline.RunByProviderID(ctx, runID, payload.ProviderID, settings.MaxConcurrentFetches)
	if err != nil {
		return failure(err)
	}
	summary, err := afterCollection(ctx, h.Recovery, results)
	if err != nil {
		return failure(err)
	}
	return complete(task, summary)
}
