package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

type CollectionRunQueue interface {
	EnqueueMany(context.Context, []int64) (domain.Run, error)
	EnqueueActive(context.Context) (domain.Run, error)
	EnqueueProvider(context.Context, int64) (domain.Run, error)
}

type CollectionRuns struct {
	Queue        CollectionRunQueue
	MaxBatchSize int
}

func (s CollectionRuns) Create(ctx context.Context, ids []int64) (domain.Run, error) {
	if err := validation.IDs(ids, s.MaxBatchSize); err != nil {
		return domain.Run{}, err
	}
	unique := make([]int64, 0, len(ids))
	seen := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if !seen[id] {
			unique = append(unique, id)
			seen[id] = true
		}
	}
	return s.Queue.EnqueueMany(ctx, unique)
}

func (s CollectionRuns) CreateActive(ctx context.Context) (domain.Run, error) {
	return s.Queue.EnqueueActive(ctx)
}

func (s CollectionRuns) CreateByProviderID(ctx context.Context, providerID int64) (domain.Run, error) {
	if err := validation.ID(providerID); err != nil {
		return domain.Run{}, err
	}
	return s.Queue.EnqueueProvider(ctx, providerID)
}
