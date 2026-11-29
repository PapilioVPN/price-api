// Package asynq owns engine task protocols and native queue submission.
package asynq

import (
	"context"
	"encoding/json"
	"time"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

const (
	TypeSingle     = "pricing:engine:fetcher"
	TypeCollection = "pricing:engine:fetchers"
	TypeActive     = "pricing:engine:active"
	TypeProvider   = "pricing:engine:provider"
	TypeScheduled  = "pricing:engine:scheduled"
	TypeRefetch    = "pricing:engine:refetch"
)

type SinglePayload struct {
	FetcherID int64 `json:"fetcher_id"`
}
type CollectionPayload struct {
	FetcherIDs []int64 `json:"fetcher_ids"`
}
type ActivePayload struct{}
type ProviderPayload struct {
	ProviderID int64 `json:"provider_id"`
}

type Client struct {
	Queue              *asynq.Client
	QueueName          string
	Timeout, Retention time.Duration
	MaxRetry           int
}

func (c Client) EnqueueSingle(ctx context.Context, id int64) (domain.Run, error) {
	data, err := json.Marshal(SinglePayload{FetcherID: id})
	if err != nil {
		return domain.Run{}, err
	}
	return c.enqueue(ctx, asynq.NewTask(TypeSingle, data))
}
func (c Client) EnqueueMany(ctx context.Context, ids []int64) (domain.Run, error) {
	data, err := json.Marshal(CollectionPayload{FetcherIDs: ids})
	if err != nil {
		return domain.Run{}, err
	}
	return c.enqueue(ctx, asynq.NewTask(TypeCollection, data))
}
func (c Client) EnqueueActive(ctx context.Context) (domain.Run, error) {
	data, err := json.Marshal(ActivePayload{})
	if err != nil {
		return domain.Run{}, err
	}
	return c.enqueue(ctx, asynq.NewTask(TypeActive, data))
}
func (c Client) EnqueueProvider(ctx context.Context, id int64) (domain.Run, error) {
	data, err := json.Marshal(ProviderPayload{ProviderID: id})
	if err != nil {
		return domain.Run{}, err
	}
	return c.enqueue(ctx, asynq.NewTask(TypeProvider, data))
}

func (c Client) EnqueueRefetch(ctx context.Context, providerID int64) (domain.Run, error) {
	data, err := json.Marshal(ProviderPayload{ProviderID: providerID})
	if err != nil {
		return domain.Run{}, err
	}
	return c.enqueue(ctx, asynq.NewTask(TypeRefetch, data))
}

func (c Client) enqueue(ctx context.Context, task *asynq.Task) (domain.Run, error) {
	info, err := c.Queue.EnqueueContext(ctx, task, c.options()...)
	if err != nil {
		return domain.Run{}, &QueueError{Cause: err}
	}
	return domain.Run{ID: info.ID, Queue: info.Queue}, nil
}

func (c Client) options() []asynq.Option {
	return []asynq.Option{asynq.Queue(c.QueueName), asynq.Timeout(c.Timeout),
		asynq.MaxRetry(c.MaxRetry), asynq.Retention(c.Retention)}
}

type QueueError struct{ Cause error }

func (*QueueError) Error() string          { return "engine request could not be queued" }
func (e *QueueError) Unwrap() error        { return e.Cause }
func (e *QueueError) Is(target error) bool { return target == domain.ErrQueueUnavailable }
