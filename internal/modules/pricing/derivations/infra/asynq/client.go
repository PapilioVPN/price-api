// Package asynq owns derivations task identities and native queue submission.
package asynq

import (
	"context"
	"encoding/json"
	"time"

	"github.com/hibiken/asynq"

	calculatorqueue "github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/infra/asynq"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
)

const (
	TypeSingle     = "pricing:derivations:single"
	TypeCollection = "pricing:derivations:collection"
	TypeActive     = "pricing:derivations:active"
)

type SinglePayload struct {
	AssetCode string `json:"asset_code"`
}
type CollectionPayload struct {
	AssetCodes []string `json:"asset_codes"`
}
type ActivePayload struct{}

type Client struct {
	Queue              *asynq.Client
	QueueName          string
	Timeout, Retention time.Duration
	MaxRetry           int
}

func (c Client) EnqueueSingle(ctx context.Context, code string) (domain.Run, error) {
	data, err := json.Marshal(SinglePayload{AssetCode: code})
	if err != nil {
		return domain.Run{}, err
	}
	return c.enqueue(ctx, asynq.NewTask(TypeSingle, data))
}

func (c Client) EnqueueMany(ctx context.Context, codes []string) (domain.Run, error) {
	data, err := json.Marshal(CollectionPayload{AssetCodes: codes})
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

func (*QueueError) Error() string          { return "derivations request could not be queued" }
func (e *QueueError) Unwrap() error        { return e.Cause }
func (e *QueueError) Is(target error) bool { return target == domain.ErrQueueUnavailable }

func (c Client) EnqueueBySourceCode(ctx context.Context, code string) (domain.Run, error) {
	data, err := json.Marshal(calculatorqueue.PriceSavedPayload{AssetCode: code})
	if err != nil {
		return domain.Run{}, err
	}
	return c.enqueue(ctx, asynq.NewTask(calculatorqueue.TypeDerivationSourceSaved, data))
}
func (c Client) EnqueueBySourceCodes(ctx context.Context, codes []string) (domain.Run, error) {
	data, err := json.Marshal(calculatorqueue.PricesSavedPayload{AssetCodes: codes})
	if err != nil {
		return domain.Run{}, err
	}
	return c.enqueue(ctx, asynq.NewTask(calculatorqueue.TypeDerivationSourcesSaved, data))
}
