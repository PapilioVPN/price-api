package asynq

import (
	"context"
	"errors"
	"time"

	"github.com/hibiken/asynq"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/charts/domain"
	"github.com/PapilioVPN/price-api/internal/settings"
)

type Client struct {
	Queue  *asynq.Client
	Policy settings.ChartsConfig
}

// Enqueue requests the same persistence operation used by the native scheduler.
func (c Client) Enqueue(ctx context.Context) (string, error) {
	return c.enqueue(ctx, TypeFlush, c.Policy.FlushInterval)
}

func (c Client) EnqueueCompaction(ctx context.Context) (string, error) {
	return c.enqueue(ctx, TypeCompact, c.Policy.History.CompactionInterval)
}

func (c Client) enqueue(ctx context.Context, taskType string, interval time.Duration) (string, error) {
	info, err := c.Queue.EnqueueContext(ctx, asynq.NewTask(taskType, nil),
		asynq.Queue(c.Policy.Queue), asynq.Timeout(c.Policy.Timeout), asynq.MaxRetry(c.Policy.MaxRetry),
		asynq.Retention(c.Policy.Retention), asynq.Unique(c.Policy.Timeout+interval))
	if errors.Is(err, asynq.ErrDuplicateTask) {
		return "", errors.Join(domain.ErrAlreadyQueued, err)
	}
	if err != nil {
		return "", errors.Join(domain.ErrQueueUnavailable, err)
	}
	return info.ID, nil
}
