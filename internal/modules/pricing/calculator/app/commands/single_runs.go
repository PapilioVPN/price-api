// Package commands accepts calculator execution requests independently of HTTP and queue protocols.
package commands

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/calculator/domain"
)

type SingleRunQueue interface {
	EnqueueSingle(context.Context, int64) (domain.Run, error)
}

// SingleRuns submits only identity. The worker reads authoritative configuration.
type SingleRuns struct{ Queue SingleRunQueue }

func (s SingleRuns) Create(ctx context.Context, assetID int64) (domain.Run, error) {
	if err := validation.ID(assetID); err != nil {
		return domain.Run{}, err
	}
	return s.Queue.EnqueueSingle(ctx, assetID)
}
