package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
)

type CollectionRunQueue interface {
	EnqueueMany(context.Context, []string) (domain.Run, error)
	EnqueueActive(context.Context) (domain.Run, error)
}

type CollectionRuns struct {
	Queue        CollectionRunQueue
	MaxBatchSize int
}

func (s CollectionRuns) Create(ctx context.Context, codes []string) (domain.Run, error) {
	if err := validation.RunCodes(codes, s.MaxBatchSize); err != nil {
		return domain.Run{}, err
	}
	unique := make([]string, 0, len(codes))
	seen := make(map[string]bool, len(codes))
	for _, code := range codes {
		if !seen[code] {
			seen[code] = true
			unique = append(unique, code)
		}
	}
	return s.Queue.EnqueueMany(ctx, unique)
}

func (s CollectionRuns) CreateActive(ctx context.Context) (domain.Run, error) {
	return s.Queue.EnqueueActive(ctx)
}
