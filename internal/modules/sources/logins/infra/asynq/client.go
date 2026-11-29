// Package asynq owns the login task wire protocol and native queue producer.
package asynq

import (
	"context"
	"encoding/json"
	"time"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
)

const (
	TypeRun       = "sources:logins:run"
	TypeAutomatic = "sources:logins:automatic"
	TypeSucceeded = "sources:logins:succeeded"
)

// Payload contains identity only; login secrets never enter task payloads or results.
type Payload struct {
	ProviderID int64 `json:"provider_id"`
}

type Client struct {
	Queue              *asynq.Client
	QueueName          string
	Timeout, Retention time.Duration
	MaxRetry           int
}

func (c Client) Enqueue(ctx context.Context, providerID int64) (domain.Run, error) {
	return c.enqueue(ctx, TypeRun, providerID)
}

func (c Client) EnqueueAutomatic(ctx context.Context, providerID int64) (domain.Run, error) {
	return c.enqueue(ctx, TypeAutomatic, providerID)
}

// Asynq exposes per-task enqueue, not a multi-task transaction. Keep each native
// publication observable and report how many succeeded before an error.
func (c Client) EnqueueAutomaticMany(ctx context.Context, providerIDs []int64) (int, error) {
	for i, id := range providerIDs {
		if _, err := c.enqueue(ctx, TypeAutomatic, id); err != nil {
			return i, err
		}
	}
	return len(providerIDs), nil
}

func (c Client) PublishSucceeded(ctx context.Context, providerID int64) (domain.Run, error) {
	return c.enqueue(ctx, TypeSucceeded, providerID)
}

func (c Client) enqueue(ctx context.Context, taskType string, providerID int64) (domain.Run, error) {
	data, err := json.Marshal(Payload{ProviderID: providerID})
	if err != nil {
		return domain.Run{}, err
	}
	info, err := c.Queue.EnqueueContext(ctx, asynq.NewTask(taskType, data), asynq.Queue(c.QueueName),
		asynq.Timeout(c.Timeout), asynq.MaxRetry(c.MaxRetry), asynq.Retention(c.Retention))
	if err != nil {
		return domain.Run{}, &QueueError{Cause: err}
	}
	return domain.Run{ID: info.ID, Queue: info.Queue}, nil
}

// QueueError is safe to display while preserving native cancellation and transport causes.
type QueueError struct{ Cause error }

func (*QueueError) Error() string          { return "login request could not be queued" }
func (e *QueueError) Unwrap() error        { return e.Cause }
func (e *QueueError) Is(target error) bool { return target == domain.ErrQueueUnavailable }
