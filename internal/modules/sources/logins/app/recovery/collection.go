package recovery

import (
	"context"
	"errors"

	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/app/execution"
	"github.com/PapilioVPN/price-api/internal/modules/sources/logins/domain"
)

type CollectionQueue interface {
	EnqueueAutomaticMany(context.Context, []int64) (int, error)
}

type Collection struct {
	Matcher *execution.AutoLoginMatcher
	Queue   CollectionQueue
}

// Request publishes at most one login per provider in this materialized run.
// Native Asynq submission may partially succeed; it is not an atomic batch.
func (s Collection) Request(ctx context.Context, inputs []domain.RecoveryObservation) (int, error) {
	ids := make([]int64, 0)
	seen := make(map[int64]bool)
	var failures error
	for _, input := range inputs {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if seen[input.ProviderID] {
			continue
		}
		matched, err := s.Matcher.Match(input)
		failures = errors.Join(failures, err)
		if matched {
			seen[input.ProviderID] = true
			ids = append(ids, input.ProviderID)
		}
	}
	if len(ids) == 0 {
		return 0, failures
	}
	count, err := s.Queue.EnqueueAutomaticMany(ctx, ids)
	return count, errors.Join(failures, err)
}
