// Package asynq owns calculator task identities and native queue submission.
package asynq

import (
	"context"
	"encoding/json"
	"time"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
	"github.com/hibiken/asynq"
)

const (
	TypeSingle     = "pricing:calculator:asset"
	TypeCollection = "pricing:calculator:assets"
	TypeActive     = "pricing:calculator:active"
	TypeScheduled  = "pricing:calculator:scheduled"
)

type SinglePayload struct {
	AssetID int64 `json:"asset_id"`
}
type CollectionPayload struct {
	AssetIDs []int64 `json:"asset_ids"`
}
type ActivePayload struct{}

type Client struct {
	Queue              *asynq.Client
	QueueName          string
	Timeout, Retention time.Duration
	MaxRetry           int
}

func (c Client) EnqueueSingle(ctx context.Context, id int64) (domain.Run, error) {
	data, err := json.Marshal(SinglePayload{AssetID: id})
	if err != nil {
		return domain.Run{}, err
	}
	return c.enqueue(ctx, asynq.NewTask(TypeSingle, data))
}

func (c Client) EnqueueMany(ctx context.Context, ids []int64) (domain.Run, error) {
	data, err := json.Marshal(CollectionPayload{AssetIDs: ids})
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

// QueueError keeps native causes inspectable while keeping queue details out of HTTP errors.
type QueueError struct{ Cause error }

func (*QueueError) Error() string          { return "calculator request could not be queued" }
func (e *QueueError) Unwrap() error        { return e.Cause }
func (e *QueueError) Is(target error) bool { return target == domain.ErrQueueUnavailable }
