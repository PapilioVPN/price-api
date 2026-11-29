// Package commands owns engine execution requests independently of their transports.
package commands

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/engine/domain"
)

type SingleRunQueue interface {
	EnqueueSingle(context.Context, int64) (domain.Run, error)
}

// SingleRuns accepts identities only. Eligibility is checked by the worker against
// current configuration, rather than copying configuration into a queued task.
type SingleRuns struct{ Queue SingleRunQueue }

func (s SingleRuns) Create(ctx context.Context, fetcherID int64) (domain.Run, error) {
	if err := validation.ID(fetcherID); err != nil {
		return domain.Run{}, err
	}
	return s.Queue.EnqueueSingle(ctx, fetcherID)
}
