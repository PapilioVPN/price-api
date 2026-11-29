package commands

import (
	"context"

	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/app/validation"
	"github.com/PapilioVPN/price-api/internal/modules/pricing/bubbles/domain"
)

type SingleRunQueue interface {
	EnqueueSingle(context.Context, string) (domain.Run, error)
}

// SingleRuns submits an exact code without reading configuration or prices.
type SingleRuns struct{ Queue SingleRunQueue }

func (s SingleRuns) Create(ctx context.Context, code string) (domain.Run, error) {
	if err := validation.RunCode(code); err != nil {
		return domain.Run{}, err
	}
	return s.Queue.EnqueueSingle(ctx, code)
}
