package services

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/derivations/domain"
)

type CollectionRunQueue interface {
	EnqueueMany(context.Context, []string) (domain.Run, error)
	EnqueueActive(context.Context) (domain.Run, error)
	EnqueueBySourceCode(context.Context, string) (domain.Run, error)
	EnqueueBySourceCodes(context.Context, []string) (domain.Run, error)
}

type CollectionRuns struct {
	Queue        CollectionRunQueue
	MaxBatchSize int
}

func (s CollectionRuns) Create(ctx context.Context, codes []string) (domain.Run, error) {
	if err := validateRunCodes(codes, s.MaxBatchSize); err != nil {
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

func validateRunCodes(codes []string, max int) error {
	if len(codes) == 0 || len(codes) > max {
		return domain.ErrInvalidInput
	}
	return validation.Codes("asset_codes", codes)
}

func (s CollectionRuns) CreateBySourceCode(ctx context.Context, code string) (domain.Run, error) {
	if err := validation.Code("source_asset_code", code); err != nil {
		return domain.Run{}, err
	}
	return s.Queue.EnqueueBySourceCode(ctx, code)
}
func (s CollectionRuns) CreateBySourceCodes(ctx context.Context, codes []string) (domain.Run, error) {
	if err := validateRunCodes(codes, s.MaxBatchSize); err != nil {
		return domain.Run{}, err
	}
	return s.Queue.EnqueueBySourceCodes(ctx, codes)
}
